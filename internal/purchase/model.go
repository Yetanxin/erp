// Package purchase 是"采购"业务域。
//
// 本轮实现的是**采购订单建单**：列表、新建（草稿）、详情。
// 审核、入库、库存变化属于下一轮，届时会引入与库存模块的事务协作。
//
// 分层与商品/供应商一致：handler（HTTP）→ service（规则/校验）→ repo（SQL + 事务）。
package purchase

import "time"

// 状态常量用 iota 定义，避免代码里散落魔法数字 0/1/2/3。
const (
	StatusDraft     = 0 // 草稿：可以改、可以删
	StatusApproved  = 1 // 已审核：等待入库
	StatusCompleted = 2 // 已完成：入库完毕
	StatusCancelled = 3 // 已取消
)

// Order 是采购订单表头 + 供应商名称（JOIN 得来，便于列表展示）。
type Order struct {
	ID           int64
	OrderNo      string
	SupplierID   int64
	SupplierName string
	Status       int
	TotalAmount  string // DECIMAL 用 string 承接，避免浮点精度损失
	Remark       string
	CreatedBy    string // 创建人（登录用户名）
	CreatedAt    time.Time
}

// StatusText 把状态码翻译成中文。
// 放在 Go 侧而不是模板里，是因为模板里写 4 个 if 分支既难读，也容易漏掉新增的状态。
func (o Order) StatusText() string {
	switch o.Status {
	case StatusDraft:
		return "草稿"
	case StatusApproved:
		return "已审核"
	case StatusCompleted:
		return "已完成"
	case StatusCancelled:
		return "已取消"
	default:
		return "未知"
	}
}

// StatusClass 返回 CSS 类名后缀，供模板着色使用（draft/approved/completed/cancelled）。
func (o Order) StatusClass() string {
	switch o.Status {
	case StatusDraft:
		return "draft"
	case StatusApproved:
		return "approved"
	case StatusCompleted:
		return "completed"
	case StatusCancelled:
		return "cancelled"
	default:
		return "draft"
	}
}

// IsDraft 表示"还能编辑"。
// 这条判断以后会被"编辑、审核、删除"等多个操作复用，所以提取成方法，
// 而不是在每处都写 o.Status == 0。
func (o Order) IsDraft() bool {
	return o.Status == StatusDraft
}

// IsApproved 表示"已审核、等待入库"。
func (o Order) IsApproved() bool {
	return o.Status == StatusApproved
}

// IsCompleted 表示"已入库完成"。
func (o Order) IsCompleted() bool {
	return o.Status == StatusCompleted
}

// ReceiptInfo 是挂在订单详情页上的入库单摘要（没有入库时为零值 + Found=false）。
type ReceiptInfo struct {
	Found     bool
	ID        int64
	ReceiptNo string
	PayableNo string // 入库时自动生成的应付单号（本轮新增）
	CreatedAt time.Time
}

// Item 是订单明细行。
//
// 注意 Quantity/UnitPrice/Amount 都是 string：
// 这些值来自 DECIMAL 列，用 string 承接可以保证"页面显示什么，就是库里存什么"，
// 不会因为经过 float64 而出现 18.5000 变成 18.499999 之类的显示事故。
type Item struct {
	ID          int64
	LineNo      int
	ProductID   int64
	ProductSKU  string
	ProductName string
	Unit        string
	Quantity    string
	UnitPrice   string
	Amount      string
}

// ProductOption / SupplierOption 是表单下拉框的数据来源。
// 单独定义而不是复用 Product/Supplier 模型，是为了只查需要的列
// （下拉框不需要价格以外的几十个字段，少查少传）。
type ProductOption struct {
	ID            int64
	SKU           string
	Name          string
	Unit          string
	PurchasePrice string // 显示为"参考价"，帮用户填单价
}

type SupplierOption struct {
	ID   int64
	Code string
	Name string
}
