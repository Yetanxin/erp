// Package inventory 是"库存"业务域，本轮只实现**只读查询**：
// 库存余额列表 + 库存流水列表。
//
// 为什么库存的"写"不在这个包里？
// 因为库存变化的正确性依赖于"来源单据 + 余额 + 流水 + 单据状态"这一组操作的原子性，
// 而这一组操作天然属于触发它的业务（采购入库、销售出库）。
// 所以写入仍在 purchase/repo.go 的事务里完成；等销售出库也要写库存时
// （第三个使用者出现），再把写入逻辑抽成 inventory 的"接收 tx"函数。
//
// 本包暂时没有 service.go：这里只有查询，没有业务规则，
// 硬加一层只做转发的 service 没有收益（与当初商品列表页的处理一致）。
package inventory

import "time"

// Balance 是库存余额的一行（连表带出商品与仓库信息）。
type Balance struct {
	ID            int64
	WarehouseName string
	SKU           string
	Name          string
	Unit          string
	Quantity      string // DECIMAL 用 string 承接，避免浮点误差
	SafetyStock   string
	// LowStock 由 SQL 直接比较得出（b.quantity < p.safety_stock）。
	// 为什么不在 Go 里比较：那需要把两个 DECIMAL 字符串转成浮点数，
	// 又回到了"用浮点处理金额/数量"的老问题。让数据库比，精确且零误差。
	LowStock  bool
	UpdatedAt time.Time
}

// Movement 是库存流水的一行。
type Movement struct {
	ID            int64
	CreatedAt     time.Time
	SKU           string
	Name          string
	BizType       string // PURCHASE_IN / SALE_OUT …
	BizNo         string // 来源单号
	QuantityDelta string // 带符号：入库为正、出库为负
	BalanceAfter  string // 变动后余额快照
	// Inbound 由 SQL 判断（quantity_delta > 0），用于页面区分正负着色。
	Inbound bool
}

// BizTypeText 把业务类型翻译成中文。
// 与订单状态一样，映射放在 Go 侧，模板里只负责展示。
func (m Movement) BizTypeText() string {
	switch m.BizType {
	case "PURCHASE_IN":
		return "采购入库"
	case "PURCHASE_RETURN":
		return "采购退货"
	case "SALE_OUT":
		return "销售出库"
	case "SALE_RETURN":
		return "销售退货"
	default:
		return m.BizType
	}
}
