package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

// FindForLogin 按登录名读出用户与其密码哈希（哈希只在登录校验时短暂使用）。
func (r *Repo) FindForLogin(ctx context.Context, username string) (User, string, error) {
	var u User
	var hash string
	err := r.db.QueryRowContext(ctx, `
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

// CreateSession 写入一条会话记录。
func (r *Repo) CreateSession(ctx context.Context, token string, userID int64, expiresAt time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)`,
		token, userID, expiresAt)
	if err != nil {
		return fmt.Errorf("创建会话: %w", err)
	}
	return nil
}

// SessionUser 校验会话并返回用户。
//
// 三个条件缺一不可（全部写在 SQL 里，避免"应用层忘了判断"）：
//  1. token 存在；
//  2. 未过期（用数据库的 NOW() 判断，不信任客户端时间）；
//  3. 用户仍然启用——用户被停用后，他手里的旧会话立即失效。
func (r *Repo) SessionUser(ctx context.Context, token string) (User, error) {
	var u User
	err := r.db.QueryRowContext(ctx, `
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

// PermsByUser 查出该用户通过角色获得的全部功能点码。
//
// 权限是"用户→角色→功能点"两级 JOIN 的结果，不存冗余副本：
// 改角色权限后，所有属于该角色的用户立即生效，不需要同步任何缓存表。
func (r *Repo) PermsByUser(ctx context.Context, userID int64) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx, `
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

// DeleteSession 删除一条会话（登出）。
func (r *Repo) DeleteSession(ctx context.Context, token string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, token); err != nil {
		return fmt.Errorf("删除会话: %w", err)
	}
	return nil
}

// DeleteExpired 清理过期会话，避免表无限增长（登录时顺手调用一次，成本很低）。
func (r *Repo) DeleteExpired(ctx context.Context) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= NOW()`); err != nil {
		return fmt.Errorf("清理过期会话: %w", err)
	}
	return nil
}
