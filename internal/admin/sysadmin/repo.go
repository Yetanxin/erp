package sysadmin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Repo 只操作系统库（erp_sys）：sys_admin / account_sets / sys_sessions。
type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

// FindAdminForLogin 按登录名取管理员与密码哈希。
func (r *Repo) FindAdminForLogin(ctx context.Context, username string) (Admin, string, error) {
	var a Admin
	var hash string
	err := r.db.QueryRowContext(ctx, `
		SELECT id, username, display_name, status, password_hash
		FROM sys_admin WHERE username = ?`, username).
		Scan(&a.ID, &a.Username, &a.DisplayName, &a.Status, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Admin{}, "", ErrAdminNotFound
	}
	if err != nil {
		return Admin{}, "", fmt.Errorf("查询系统管理员: %w", err)
	}
	return a, hash, nil
}

func (r *Repo) CreateSession(ctx context.Context, token string, adminID int64, expiresAt time.Time) error {
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO sys_sessions (token, admin_id, expires_at) VALUES (?, ?, ?)`,
		token, adminID, expiresAt); err != nil {
		return fmt.Errorf("创建管理端会话: %w", err)
	}
	return nil
}

// SessionAdmin 一次 SQL 校验三件事：token 存在、未过期、账号仍启用。
func (r *Repo) SessionAdmin(ctx context.Context, token string) (Admin, error) {
	var a Admin
	err := r.db.QueryRowContext(ctx, `
		SELECT a.id, a.username, a.display_name, a.status
		FROM sys_sessions s
		JOIN sys_admin a ON a.id = s.admin_id
		WHERE s.token = ? AND s.expires_at > NOW() AND a.status = 1`, token).
		Scan(&a.ID, &a.Username, &a.DisplayName, &a.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return Admin{}, ErrSessionInvalid
	}
	if err != nil {
		return Admin{}, fmt.Errorf("校验管理端会话: %w", err)
	}
	return a, nil
}

func (r *Repo) DeleteSession(ctx context.Context, token string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sys_sessions WHERE token = ?`, token); err != nil {
		return fmt.Errorf("删除管理端会话: %w", err)
	}
	return nil
}

func (r *Repo) DeleteExpiredSessions(ctx context.Context) {
	// 清理失败不影响登录，只是表会慢慢变大。
	_, _ = r.db.ExecContext(ctx, `DELETE FROM sys_sessions WHERE expires_at <= NOW()`)
}

// ListSets 列出账套（按创建时间倒序）。
func (r *Repo) ListSets(ctx context.Context, limit int) ([]AccountSet, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, code, name, db_name, remark, status, created_at
		FROM account_sets ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询账套: %w", err)
	}
	defer rows.Close()

	items := make([]AccountSet, 0, 8)
	for rows.Next() {
		var s AccountSet
		if err := rows.Scan(&s.ID, &s.Code, &s.Name, &s.DBName, &s.Remark, &s.Status, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("读取账套行: %w", err)
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历账套: %w", err)
	}
	return items, nil
}

// GetSet 按 ID 取账套（用户管理页需要 db_name）。
func (r *Repo) GetSet(ctx context.Context, id int64) (AccountSet, error) {
	var s AccountSet
	err := r.db.QueryRowContext(ctx, `
		SELECT id, code, name, db_name, remark, status, created_at
		FROM account_sets WHERE id = ?`, id).
		Scan(&s.ID, &s.Code, &s.Name, &s.DBName, &s.Remark, &s.Status, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountSet{}, ErrNotFound
	}
	if err != nil {
		return AccountSet{}, fmt.Errorf("查询账套: %w", err)
	}
	return s, nil
}

// SetExists 判断账套编码或库名是否已被占用（建库前快速失败用）。
func (r *Repo) SetExists(ctx context.Context, code, dbName string) (bool, error) {
	var n int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM account_sets WHERE code = ? OR db_name = ?`, code, dbName).
		Scan(&n); err != nil {
		return false, fmt.Errorf("查询账套是否已存在: %w", err)
	}
	return n > 0, nil
}

// CreateSet 登记账套。
//
// 唯一性由数据库的 uk_account_sets_code / uk_account_sets_db 保证，
// 不用"先查后插"（并发下两个请求会同时查不到）。
func (r *Repo) CreateSet(ctx context.Context, p CreateSetParams) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO account_sets (code, name, db_name, remark, status)
		VALUES (?, ?, ?, ?, 1)`, p.Code, p.Name, p.DBName, p.Remark)
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return 0, ErrCodeExists
		}
		return 0, fmt.Errorf("写入账套: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("获取账套 ID: %w", err)
	}
	return id, nil
}
