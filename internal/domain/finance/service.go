package finance

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yetanxin/erp/internal/platform/decimal"
	"github.com/Yetanxin/erp/internal/platform/form"
)

const (
	methodMaxLen = 16
	remarkMaxLen = 255
)

// Service 承载财务域的业务规则。
//
// 为什么财务这里要加 service 而 inventory 没有：
// 库存查询没有规则；而登记付款要做"金额格式校验 + 日期解析 + 欠款上限校验"，
// 这些规则必须有个明确的归属，不能让 handler 或 repo 各写一半。
type Service struct {
	repo *Repo
}

func NewService(repo *Repo) *Service {
	return &Service{repo: repo}
}

func (s *Service) Payables(ctx context.Context, limit int) ([]Payable, error) {
	return s.repo.Payables(ctx, limit)
}

func (s *Service) Payments(ctx context.Context, limit int) ([]Payment, error) {
	return s.repo.Payments(ctx, limit)
}

func (s *Service) SupplierOptions(ctx context.Context, limit int) ([]SupplierOption, error) {
	return s.repo.EnabledSuppliers(ctx, limit)
}

func (s *Service) PaymentByID(ctx context.Context, id int64) (Payment, error) {
	return s.repo.PaymentByID(ctx, id)
}

// OpenPayables 返回某供应商未结清的应付单（核销页的可选项）。
func (s *Service) OpenPayables(ctx context.Context, supplierID int64) ([]Payable, error) {
	return s.repo.OpenPayables(ctx, supplierID, 200)
}

// CreateWriteOff 校验核销金额格式后写入分配明细，返回本次核销合计。
//
// 入参 raw 是"应付单 ID → 用户填写的金额字符串"。
// 只做格式校验；额度是否够用必须由 repo 在事务内用 SQL 判断
// （否则查完到写入之间别人可能已经核销过）。
func (s *Service) CreateWriteOff(ctx context.Context, paymentID int64, raw map[int64]string, createdBy string) (string, error) {
	errs := form.New()
	lines := make([]WriteOffLine, 0, len(raw))

	for payableID, amountStr := range raw {
		amount := strings.TrimSpace(amountStr)
		if amount == "" {
			continue // 留空 = 本次不核销这一张
		}
		if !decimal.IsMoney(amount) {
			errs.Add("alloc", "核销金额需为最多 12 位整数、2 位小数的非负数")
			continue
		}
		if decimal.IsZero(amount) {
			continue // 填 0 与不填等价，忽略即可
		}
		lines = append(lines, WriteOffLine{PayableID: payableID, Amount: amount})
	}

	if errs.Any() {
		return "", errs
	}
	if len(lines) == 0 {
		return "", ErrNoWriteOffLines
	}
	return s.repo.CreateWriteOff(ctx, paymentID, lines, createdBy)
}

// CreatePayment 校验并登记付款，返回付款单号。
func (s *Service) CreatePayment(ctx context.Context, in CreatePaymentInput, createdBy string) (string, error) {
	params, fieldErr := normalizePaymentInput(in)
	if fieldErr != nil {
		return "", fieldErr
	}
	params.CreatedBy = createdBy
	return s.repo.CreatePayment(ctx, params)
}

// normalizePaymentInput 做格式校验与默认值处理。
//
// 这里**不校验**"金额是否超过未结应付"：那是需要读数据库的业务规则，
// 必须和写入在同一个事务里判断（repo.CreatePayment 内），否则查完就被别处改了。
func normalizePaymentInput(in CreatePaymentInput) (PaymentParams, *form.FieldError) {
	errs := form.New()

	supplierID, err := strconv.ParseInt(strings.TrimSpace(in.SupplierID), 10, 64)
	if err != nil || supplierID <= 0 {
		errs.Add("supplier_id", "请选择供应商")
	}

	amount := strings.TrimSpace(in.Amount)
	switch {
	case amount == "":
		errs.Add("amount", "请填写付款金额")
	case !decimal.IsMoney(amount):
		errs.Add("amount", "付款金额需为最多 12 位整数、2 位小数的非负数")
	case decimal.IsZero(amount):
		// 金额为 0 的付款单没有业务意义，只会污染账目。
		errs.Add("amount", "付款金额必须大于 0")
	}

	// 付款日期：留空默认今天；填了就必须是合法日期。
	paidAt := time.Now()
	if v := strings.TrimSpace(in.PaidAt); v != "" {
		parsed, err := time.Parse("2006-01-02", v)
		if err != nil {
			errs.Add("paid_at", "付款日期格式应为 YYYY-MM-DD")
		} else {
			paidAt = parsed
		}
	}

	method := strings.TrimSpace(in.Method)
	if method == "" {
		method = "转账"
	}
	if utf8.RuneCountInString(method) > methodMaxLen {
		errs.Add("method", "付款方式最多 16 个字符")
	}

	remark := strings.TrimSpace(in.Remark)
	if utf8.RuneCountInString(remark) > remarkMaxLen {
		errs.Add("remark", "备注最多 255 个字符")
	}

	if errs.Any() {
		return PaymentParams{}, errs
	}

	return PaymentParams{
		SupplierID: supplierID,
		Amount:     amount,
		PaidAt:     paidAt,
		Method:     method,
		Remark:     remark,
	}, nil
}
