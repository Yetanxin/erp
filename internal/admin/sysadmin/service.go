package sysadmin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/Yetanxin/erp/internal/platform/form"
)

// 账套编码规则：小写字母开头，允许小写字母/数字/下划线，3~16 位。
// 限制小写是为了让它能直接拼进库名（MySQL 库名在 Linux 上区分大小写）。
var reSetCode = regexp.MustCompile(`^[a-z][a-z0-9_]{2,15}$`)

type Service struct {
	repo *Repo
}

func NewService(repo *Repo) *Service {
	return &Service{repo: repo}
}

// Login 校验管理员账号密码并签发会话。
func (s *Service) Login(ctx context.Context, username, password string) (string, Admin, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return "", Admin{}, ErrInvalidCredentials
	}

	a, hash, err := s.repo.FindAdminForLogin(ctx, username)
	if errors.Is(err, ErrAdminNotFound) {
		return "", Admin{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", Admin{}, err
	}
	if !a.Enabled() {
		return "", Admin{}, ErrAdminDisabled
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return "", Admin{}, ErrInvalidCredentials
	}

	token, err := newToken()
	if err != nil {
		return "", Admin{}, err
	}
	if err := s.repo.CreateSession(ctx, token, a.ID, time.Now().Add(SessionTTL)); err != nil {
		return "", Admin{}, err
	}
	s.repo.DeleteExpiredSessions(ctx)
	return token, a, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repo.DeleteSession(ctx, token)
}

func (s *Service) Authenticate(ctx context.Context, token string) (Admin, error) {
	if token == "" {
		return Admin{}, ErrSessionInvalid
	}
	return s.repo.SessionAdmin(ctx, token)
}

func (s *Service) ListSets(ctx context.Context, limit int) ([]AccountSet, error) {
	return s.repo.ListSets(ctx, limit)
}

// CreateSet 校验并登记账套。
func (s *Service) CreateSet(ctx context.Context, in CreateSetInput) (int64, error) {
	params, fieldErr := normalizeCreateSet(in)
	if fieldErr != nil {
		return 0, fieldErr
	}
	return s.repo.CreateSet(ctx, params)
}

// normalizeCreateSet 做格式校验与默认值处理。
//
// 库名默认由编码派生（erp_<code>）：让"账套编码"成为唯一入口，
// 少一个需要人填的字段，就少一处填错的机会。
func normalizeCreateSet(in CreateSetInput) (CreateSetParams, error) {
	errs := form.New()

	code := strings.ToLower(strings.TrimSpace(in.Code))
	if code == "" {
		errs.Add("code", "账套编码不能为空")
	} else if !reSetCode.MatchString(code) {
		errs.Add("code", "账套编码需为小写字母开头、3~16 位小写字母/数字/下划线")
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		errs.Add("name", "账套名称不能为空")
	} else if utf8.RuneCountInString(name) > 64 {
		errs.Add("name", "账套名称最多 64 个字符")
	}

	dbName := strings.ToLower(strings.TrimSpace(in.DBName))
	if dbName == "" && code != "" {
		dbName = "erp_" + code
	}
	if dbName != "" && !reSetCode.MatchString(strings.TrimPrefix(dbName, "erp_")) {
		errs.Add("db_name", "库名格式不合法")
	}

	remark := strings.TrimSpace(in.Remark)
	if utf8.RuneCountInString(remark) > 255 {
		errs.Add("remark", "备注最多 255 个字符")
	}

	if errs.Any() {
		return CreateSetParams{}, errs
	}

	return CreateSetParams{Code: code, Name: name, DBName: dbName, Remark: remark}, nil
}

// newToken 生成 32 字节随机令牌（必须 crypto/rand，math/rand 可预测）。
func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成会话令牌: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
