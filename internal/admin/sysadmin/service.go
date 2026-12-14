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

// SetProvisioner 是"把账套真正建出来"的能力，由 internal/admin/provision 实现。
//
// 用接口而不是直接依赖具体类型：sysadmin 只需要"建库/初始化/清理"三个动作，
// 不该知道 DSN 怎么拼、SQL 文件在哪。
type SetProvisioner interface {
	CreateSet(ctx context.Context, dbName string) error
	InitOperator(ctx context.Context, dbName, username, password, roleCode string) error
	Drop(ctx context.Context, dbName string) error
}

type Service struct {
	repo        *Repo
	provisioner SetProvisioner
}

func NewService(repo *Repo, provisioner SetProvisioner) *Service {
	return &Service{repo: repo, provisioner: provisioner}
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

// CreateSet 校验 → 建库 → 执行迁移 → 建操作员并赋角色 → 登记账套。
//
// 失败时必须清理：MySQL 的 DDL（CREATE DATABASE/TABLE）会隐式提交、无法回滚，
// 不显式 Drop 就会留下"有表但没登记"的孤儿库，下次同编码再建会撞名。
func (s *Service) CreateSet(ctx context.Context, in CreateSetInput) (int64, error) {
	params, fieldErr := normalizeCreateSet(in)
	if fieldErr != nil {
		return 0, fieldErr
	}

	// 先查重：建库是不可回滚的 DDL，能在建库之前拒绝就别建。
	// 唯一索引仍然是最终防线（并发下两个请求可能同时通过这里的检查）。
	exists, err := s.repo.SetExists(ctx, params.Code, params.DBName)
	if err != nil {
		return 0, err
	}
	if exists {
		return 0, ErrCodeExists
	}

	if err := s.provisioner.CreateSet(ctx, params.DBName); err != nil {
		return 0, fmt.Errorf("%w: %v", ErrProvisionFailed, err)
	}

	// 新库是空的，必须先有操作员才能登录业务端；角色用内置的「账套主管」。
	if err := s.provisioner.InitOperator(ctx, params.DBName,
		DefaultOperatorUsername, DefaultOperatorPassword, DefaultOperatorRole); err != nil {
		_ = s.provisioner.Drop(ctx, params.DBName)
		return 0, fmt.Errorf("%w: %v", ErrProvisionFailed, err)
	}

	id, err := s.repo.CreateSet(ctx, params)
	if err != nil {
		// 登记失败（并发撞名）→ 删掉刚建的库，避免留下孤儿
		_ = s.provisioner.Drop(ctx, params.DBName)
		return 0, err
	}
	return id, nil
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
