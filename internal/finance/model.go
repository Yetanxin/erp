// Package finance 是"财务"业务域（应收应付、收付款、核销）。
//
// 本轮只实现**应付账款的查询**；应付的生成发生在采购入库的事务里
// （见 purchase/repo.go 的 Receive），因为"收货"和"欠款"必须同时成立。
//
// 后续会在这个包里加：付款登记（payments）、核销明细（write_off_details）、核销撤销。
// 与 inventory 一样，当前只有查询，所以没有 service 层。
package finance

import "time"

// 应付单状态。
const (
	PayableUnsettled = 0 // 未结清：还没收到任何付款核销
	PayablePartial   = 1 // 部分结清：核销了一部分
	PayableSettled   = 2 // 已结清：未结金额为 0
)

// Payable 是应付账款列表的一行（连表带出供应商名称与来源入库单号）。
type Payable struct {
	ID            int64
	PayableNo     string
	SupplierName  string
	ReceiptNo     string
	Amount        string // 应付总额
	SettledAmount string // 已核销
	Outstanding   string // 未结金额 = Amount - SettledAmount（由 SQL 计算）
	Status        int
	CreatedAt     time.Time
}

// StatusText 把状态码翻译成中文（映射留在 Go 侧，模板只负责展示）。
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
		return "cancelled" // 未结清用醒目色（复用已有样式）
	case PayablePartial:
		return "approved"
	case PayableSettled:
		return "completed"
	default:
		return "draft"
	}
}
