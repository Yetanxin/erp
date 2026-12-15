package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Repo 是无状态的 SQL 层：**不再持有连接**，由调用方按请求传入账套库。
//
// 这是"多账套"带来的必要变化：一个进程要服务多个账套库，
// 任何在构造时就把 *sql.DB 绑死的写法都会导致串账套。
type Repo struct{}

func NewRepo() *Repo { return &Repo{} }

// FindForLogin 按登录名读出用户与其密码哈希（哈希只在登录校验时短暂使用）。
func (r *Repo) FindForLogin(ctx context.Context, db *sql.DB, username string) (User, string, error) {
	var u User
	var hash string
	err := db.QueryRowContext(ctx, `
		SELECT id, username, display_name, status, password_hash
		FROM users WHERE username = ?`, username).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.Status, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrUserNotFound
	}
	if err != nil {
		return User{}, "", fmt.Errorf("查询用户: %w", err)
	}
	return u, hash, nil
}

// CreateSession 写入一条会话记录（在所选账套库里）。
func (r *Repo) CreateSession(ctx context.Context, db *sql.DB, token string, userID int64, expiresAt time.Time) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)`,
		token, userID, expiresAt)
	if err != nil {
		return fmt.Errorf("创建会话: %w", err)
	}
	return nil
}

// SessionUser 校验会话并返回用户（在指定账套库里校验）。
func (r *Repo) SessionUser(ctx context.Context, db *sql.DB, token string) (User, error) {
	var u User
	err := db.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.display_name, u.status
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token = ? AND s.expires_at > NOW() AND u.status = 1`, token).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrSessionInvalid
	}
	if err != nil {
		return User{}, fmt.Errorf("校验会话: %w", err)
	}
	return u, nil
}

// DeleteSession 删除一条会话（登出）。
func (r *Repo) DeleteSession(ctx context.Context, db *sql.DB, token string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, token); err != nil {
		return fmt.Errorf("删除会话: %w", err)
	}
	return nil
}

// DeleteExpired 清理过期会话。
func (r *Repo) DeleteExpired(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= NOW()`); err != nil {
		return fmt.Errorf("清理过期会话: %w", err)
	}
	return nil
}

// PermsByUser 查出该用户通过角色获得的全部功能点码（在指定账套库里查）。
func (r *Repo) PermsByUser(ctx context.Context, db *sql.DB, userID int64) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT p.code
		FROM user_roles ur
		JOIN role_permissions rp ON rp.role_id = ur.role_id
		JOIN permissions p ON p.id = rp.permission_id
		JOIN roles r ON r.id = ur.role_id AND r.status = 1
		WHERE ur.user_id = ?`, userID)
	if err != nil {
		return nil, fmt.Errorf("查询用户权限: %w", err)
	}
	defer rows.Close()

	perms := make(map[string]bool, 8)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("读取权限码: %w", err)
		}
		perms[code] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历权限: %w", err)
	}
	return perms, nil
}
