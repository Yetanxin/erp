package supplier

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yetanxin/erp/internal/platform/form"
)

// ErrCodeExists 表示供应商编码重复。
var ErrCodeExists = errors.New("供应商编码已存在")

// CreateInput 是新增供应商的输入。
type CreateInput struct {
	Code    string
	Name    string
	Contact string
	Phone   string
	Address string
	Remark  string
}

// 与 migrations/0002_create_suppliers.sql 的列长度保持一致。
const (
	codeMaxLen    = 32
	nameMaxLen    = 128
	contactMaxLen = 64
	phoneMaxLen   = 32
	addressMaxLen = 255
	remarkMaxLen  = 255
)

// Service 承载供应商的业务规则。
type Service struct {
	repo *Repo
}

func NewService(repo *Repo) *Service {
	return &Service{repo: repo}
}

// List 是这个业务域对外的唯一查询入口（同 product 的理由：保持模块边界统一）。
func (s *Service) List(ctx context.Context, limit int) ([]Supplier, error) {
	return s.repo.List(ctx, limit)
}

// Create 校验并创建供应商。
func (s *Service) Create(ctx context.Context, in CreateInput) (int64, error) {
	clean, fieldErr := normalizeCreateInput(in)
	if fieldErr != nil {
		return 0, fieldErr
	}
	// 同样不做"先查后插"：唯一索引才是并发安全的防线。
	return s.repo.Create(ctx, clean)
}

func normalizeCreateInput(in CreateInput) (CreateInput, *form.FieldError) {
	errs := form.New()

	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Contact = strings.TrimSpace(in.Contact)
	in.Phone = strings.TrimSpace(in.Phone)
	in.Address = strings.TrimSpace(in.Address)
	in.Remark = strings.TrimSpace(in.Remark)

	checkLen := func(field, label, value string, max int) {
		if utf8.RuneCountInString(value) > max {
			errs.Add(field, label+"最多 "+strconv.Itoa(max)+" 个字符")
		}
	}

	if in.Code == "" {
		errs.Add("code", "供应商编码不能为空")
	} else {
		checkLen("code", "供应商编码", in.Code, codeMaxLen)
	}

	if in.Name == "" {
		errs.Add("name", "供应商名称不能为空")
	} else {
		checkLen("name", "供应商名称", in.Name, nameMaxLen)
	}

	checkLen("contact", "联系人", in.Contact, contactMaxLen)
	checkLen("phone", "联系电话", in.Phone, phoneMaxLen)
	checkLen("address", "地址", in.Address, addressMaxLen)
	checkLen("remark", "备注", in.Remark, remarkMaxLen)

	if errs.Any() {
		return in, errs
	}
	return in, nil
}
