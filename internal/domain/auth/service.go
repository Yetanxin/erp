package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Yetanxin/erp/internal/platform/setpool"
)

// Service 承载认证逻辑：选账套、校验密码、签发会话、校验会话。
type Service struct {
	repo  *Repo
	sysDB *sql.DB       // 系统库（erp_sys）：账套列表、账套合法性校验
	pool  *setpool.Pool // 账套库连接池
}

func NewService(sysDB *sql.DB, pool *setpool.Pool) *Service {
	return &Service{repo: NewRepo(), sysDB: sysDB, pool: pool}
}

// Sets 列出可登录的账套（启用状态），供登录页下拉使用。
func (s *Service) Sets(ctx context.Context) ([]SetOption, error) {
	rows, err := s.sysDB.QueryContext(ctx, `
		SELECT db_name, name FROM account_sets WHERE status = 1 ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("查询账套列表: %w", err)
	}
	defer rows.Close()

	items := make([]SetOption, 0, 4)
	for rows.Next() {
		var o SetOption
		if err := rows.Scan(&o.DBName, &o.Name); err != nil {
			return nil, fmt.Errorf("读取账套: %w", err)
		}
		items = append(items, o)
	}
	return items, rows.Err()
}

// checkSet 校验账套是否存在且启用（以 account_sets 为准，停用的账套不允许登录）。
func (s *Service) checkSet(ctx context.Context, dbName string) error {
	if dbName == "" {
		return ErrSetInvalid
	}
	var n int
	err := s.sysDB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM account_sets WHERE db_name = ? AND status = 1`, dbName).Scan(&n)
	if err != nil {
		return fmt.Errorf("校验账套: %w", err)
	}
	if n == 0 {
		return ErrSetInvalid
	}
	return nil
}

// Login 在指定账套里校验用户名密码并签发会话。
// 返回：令牌、实际使用的账套库名、用户。
func (s *Service) Login(ctx context.Context, dbName, username, password string) (string, string, User, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return "", "", User{}, ErrInvalidCredentials
	}
	if err := s.checkSet(ctx, dbName); err != nil {
		if errors.Is(err, ErrSetInvalid) {
			return "", "", User{}, ErrSetInvalid
		}
		return "", "", User{}, err
	}

	db, err := s.pool.Get(ctx, dbName)
	if err != nil {
		return "", "", User{}, err
	}

	u, hash, err := s.repo.FindForLogin(ctx, db, username)
	if errors.Is(err, ErrUserNotFound) {
		return "", "", User{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", "", User{}, err
	}
	if !u.Enabled() {
		return "", "", User{}, ErrUserDisabled
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return "", "", User{}, ErrInvalidCredentials
	}

	token, err := newToken()
	if err != nil {
		return "", "", User{}, err
	}
	if err := s.repo.CreateSession(ctx, db, token, u.ID, time.Now().Add(SessionTTL)); err != nil {
		return "", "", User{}, err
	}
	_ = s.repo.DeleteExpired(ctx, db)

	return token, dbName, u, nil
}

// Logout 删除指定账套里的会话。
func (s *Service) Logout(ctx context.Context, dbName, token string) error {
	if dbName == "" || token == "" {
		return nil
	}
	db, err := s.pool.Get(ctx, dbName)
	if err != nil {
		return nil // 账套都不存在了，会话本就无效
	}
	return s.repo.DeleteSession(ctx, db, token)
}

// Authenticate 按（账套库名 + 令牌）校验会话，返回用户与账套连接。
//
// 顺序很重要：先确认账套合法并取到连接，再在**该账套库内**校验令牌。
// 客户端改 cookie 里的库名只会导致"去另一个库查不到这个 token"，直接失效。
func (s *Service) Authenticate(ctx context.Context, dbName, token string) (User, *sql.DB, error) {
	if dbName == "" || token == "" {
		return User{}, nil, ErrSessionInvalid
	}
	if err := s.checkSet(ctx, dbName); err != nil {
		if errors.Is(err, ErrSetInvalid) {
			return User{}, nil, ErrSessionInvalid
		}
		return User{}, nil, err
	}
	db, err := s.pool.Get(ctx, dbName)
	if err != nil {
		return User{}, nil, err
	}
	u, err := s.repo.SessionUser(ctx, db, token)
	if err != nil {
		return User{}, nil, err
	}
	return u, db, nil
}

// Perms 读取指定账套内该用户的权限码集合。
func (s *Service) Perms(ctx context.Context, dbName string, db *sql.DB, userID int64) (map[string]bool, error) {
	if db == nil {
		if dbName == "" {
			return map[string]bool{}, nil
		}
		var err error
		db, err = s.pool.Get(ctx, dbName)
		if err != nil {
			return nil, err
		}
	}
	return s.repo.PermsByUser(ctx, db, userID)
}

// newToken 生成 32 字节随机令牌（必须 crypto/rand，math/rand 可预测）。
func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成会话令牌: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
