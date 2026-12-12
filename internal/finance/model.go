// Package finance 是"财务"业务域：应付账款、付款、核销。
//
// 当前进度：
//   - 应付账款：已实现（由采购入库自动生成，见 purchase/repo.go 的 Receive）
//   - 付款登记：本轮实现（钱付出去这件事本身）
//   - 核销：下一轮实现（把这笔钱分配到具体应付单，才是"结账"）
//
// 为什么"付款"和"核销"要分开：
//   现实里付款和结账经常不是同时发生的——先付一笔钱，过几天再和供应商对账，
//   然后才决定这笔钱结哪几张单。把两者合成一步，就无法处理"一笔付款核销多张应付"。
package finance

import (
	"errors"
	"time"
)

// 应付单状态。
const (
	PayableUnsettled = 0 // 未结清
	PayablePartial   = 1 // 部分结清
	PayableSettled   = 2 // 已结清
)

// 付款单状态。
const (
	PaymentValid    = 1 // 有效
	PaymentCanceled = 2 // 已撤销
)

var (
	ErrSupplierUnavailable = errors.New("供应商不存在或已停用")
	// ErrAmountExceedsDebt 表示付款金额超过该供应商当前的未结应付合计。
	// V1.0 不支持预付款（手册明确不做），所以付款金额必须有对应的欠款可冲抵。
	ErrAmountExceedsDebt = errors.New("付款金额超过该供应商的未结应付金额")

	// 核销相关的领域错误。
	ErrPaymentNotOpen      = errors.New("该付款单已核销完毕或已撤销")
	ErrPayableNotOpen      = errors.New("应付单已结清或不属于该供应商")
	ErrAllocExceedsPayment = errors.New("核销金额合计超过该付款单的未核销余额")
	ErrAllocExceedsPayable = errors.New("核销金额超过该应付单的未结金额")
	ErrNoWriteOffLines     = errors.New("请至少填写一条核销金额")
)

// Payable 是应付账款列表的一行。
type Payable struct {
	ID            int64
	PayableNo     string
	SupplierName  string
	ReceiptNo     string
	Amount        string // 应付总额
	SettledAmount string // 已核销
	Outstanding   string // 未结金额 = Amount - SettledAmount（SQL 现算）
	Status        int
	CreatedAt     time.Time
}

// StatusText 把状态码翻译成中文。
func (p Payable) StatusText() string {
	switch p.Status {
	case PayableUnsettled:
		return "未结清"
	case PayablePartial:
		return "部分结清"
	case PayableSettled:
		return "已结清"
	default:
		return "未知"
	}
}

// StatusClass 返回 CSS 类名后缀。
func (p Payable) StatusClass() string {
	switch p.Status {
	case PayableUnsettled:
		return "cancelled"
	case PayablePartial:
		return "approved"
	case PayableSettled:
		return "completed"
	default:
		return "draft"
	}
}

// Payment 是付款单列表的一行。
type Payment struct {
	ID            int64
	PaymentNo     string
	SupplierID    int64
	SupplierName  string
	Amount        string // 付款金额
	SettledAmount string // 已核销
	Unsettled     string // 未核销余额 = Amount - SettledAmount
	PaidAt        time.Time
	Method        string
	Status        int
	CreatedBy     string
	CreatedAt     time.Time
	// CanWriteOff 表示"还有未核销余额且未撤销"，由 SQL 判断，供列表页决定是否显示「核销」入口。
	CanWriteOff bool
}

// WriteOffLine 是一条核销分配：从某笔付款拿出 Amount 冲抵 PayableID 对应应付。
type WriteOffLine struct {
	PayableID int64
	Amount    string
}

func (p Payment) StatusText() string {
	switch p.Status {
	case PaymentValid:
		return "有效"
	case PaymentCanceled:
		return "已撤销"
	default:
		return "未知"
	}
}

func (p Payment) StatusClass() string {
	switch p.Status {
	case PaymentValid:
		return "completed"
	case PaymentCanceled:
		return "cancelled"
	default:
		return "draft"
	}
}

// SupplierOption 是付款表单里的供应商下拉项。
// 与 purchase 模块的同名结构体重复：两处相差无几，等第三处再抽公共主数据查询。
type SupplierOption struct {
	ID   int64
	Code string
	Name string
}

// CreatePaymentInput 是登记付款的原始表单输入。
type CreatePaymentInput struct {
	SupplierID string
	Amount     string
	PaidAt     string // 形如 2026-12-12
	Method     string
	Remark     string
}

// PaymentParams 是校验通过、准备入库的付款数据。
type PaymentParams struct {
	SupplierID int64
	Amount     string
	PaidAt     time.Time
	Method     string
	Remark     string
	CreatedBy  string
}
