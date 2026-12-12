package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Service 承载认证逻辑：校验密码、签发会话、校验会话。
type Service struct {
	repo *Repo
}

func NewService(repo *Repo) *Service {
	return &Service{repo: repo}
}

// Login 校验用户名密码并签发会话，返回令牌与用户信息。
func (s *Service) Login(ctx context.Context, username, password string) (string, User, error) {
	username = strings.TrimSpace(username)

	// 空值直接拒绝，避免为明显无效的请求去查库。
	if username == "" || password == "" {
		return "", User{}, ErrInvalidCredentials
	}

	u, hash, err := s.repo.FindForLogin(ctx, username)
	if errors.Is(err, ErrUserNotFound) {
		// 注意：对外仍报"用户名或密码错误"，不暴露"用户不存在"。
		return "", User{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", User{}, err
	}
	if !u.Enabled() {
		return "", User{}, ErrUserDisabled
	}

	// bcrypt 的校验是"把明文用哈希里的盐和 cost 重新算一遍再比较"，
	// 自带恒定时间比较，能抵抗时序攻击。
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return "", User{}, ErrInvalidCredentials
	}

	token, err := newToken()
	if err != nil {
		return "", User{}, err
	}

	if err := s.repo.CreateSession(ctx, token, u.ID, time.Now().Add(SessionTTL)); err != nil {
		return "", User{}, err
	}

	// 顺手清理过期会话；失败不影响本次登录（只是表会慢慢变大）。
	_ = s.repo.DeleteExpired(ctx)

	return token, u, nil
}

// Logout 删除会话。
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repo.DeleteSession(ctx, token)
}

// Authenticate 按令牌取回用户，供中间件在每次请求时调用。
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrSessionInvalid
	}
	return s.repo.SessionUser(ctx, token)
}

// newToken 生成 32 字节随机数并转成 64 位十六进制字符串。
//
// 必须用 crypto/rand 而不是 math/rand：
// 后者是可预测的伪随机序列，攻击者拿到几个令牌就能推算下一个，等于会话可被伪造。
func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成会话令牌: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
