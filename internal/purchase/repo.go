package purchase

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 本模块对外的领域错误。
// handler 通过 errors.Is 判断，从而不需要认识 MySQL 的错误码。
var (
	ErrNotFound            = errors.New("单据不存在")
	ErrSupplierUnavailable = errors.New("供应商不存在或已停用")
	ErrProductUnavailable  = errors.New("商品不存在或已停用")
)

// docTypePurchaseOrder 对应 doc_no_seq.doc_type。
const docTypePurchaseOrder = "PO"

// Repo 负责采购单据的读写与事务。
type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

// CreateLine 是 service 校验过格式后传给 repo 的明细行。
// ProductID 已转成 int64，数量/单价仍是 string（让 MySQL 用 DECIMAL 精确计算）。
type CreateLine struct {
	ProductID int64
	Quantity  string
	UnitPrice string
}

// CreateParams 是建单所需的全部数据。
type CreateParams struct {
	SupplierID int64
	Remark     string
	Lines      []CreateLine
}

// Create 在一个事务里完成"取单号 → 写表头 → 写明细 → 回填合计"，返回单据 ID 与单号。
//
// 为什么必须是一个事务？
// 如果取号和写表头分开提交，中间失败就会出现"单号被消耗但单据没生成"的空洞；
// 如果明细写到一半失败而表头已提交，就会出现"有单头没明细"的残缺单据。
// 事务保证这组操作要么全部生效，要么全部回滚。
func (r *Repo) Create(ctx context.Context, p CreateParams) (int64, string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", fmt.Errorf("开启事务: %w", err)
	}
	// 提交之后 Rollback 会返回 ErrTxDone，属于预期情况，忽略错误即可。
	// 用 defer 是为了任何提前 return（包括 panic）都不会漏掉回滚。
	defer func() { _ = tx.Rollback() }()

	// ---- 1) 校验供应商：存在且启用 ----
	// 放在事务内部查询，避免"校验时启用、写入时已被停用"的时间差。
	var supplierStatus int
	err = tx.QueryRowContext(ctx, `SELECT status FROM suppliers WHERE id = ?`, p.SupplierID).Scan(&supplierStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrSupplierUnavailable
	}
	if err != nil {
		return 0, "", fmt.Errorf("查询供应商: %w", err)
	}
	if supplierStatus != 1 {
		return 0, "", ErrSupplierUnavailable
	}

	// ---- 2) 分配单号 ----
	// 这一句是"每天一行计数器"的核心：
	//   当天第一次调用 → 插入 (doc_type, biz_date, 1)；
	//   之后的调用    → UPDATE seq = seq + 1。
	// UPDATE 会对该行加排他锁，直到事务提交才释放，
	// 所以并发的第二个请求会在这里等待，拿到的一定是递增且不重复的序号。
	bizDate := time.Now().Format("2006-01-02")
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO doc_no_seq (doc_type, biz_date, seq) VALUES (?, ?, 1)
		ON DUPLICATE KEY UPDATE seq = seq + 1`, docTypePurchaseOrder, bizDate); err != nil {
		return 0, "", fmt.Errorf("分配单据序号: %w", err)
	}

	var seq int64
	if err := tx.QueryRowContext(ctx, `
		SELECT seq FROM doc_no_seq WHERE doc_type = ? AND biz_date = ?`,
		docTypePurchaseOrder, bizDate).Scan(&seq); err != nil {
		return 0, "", fmt.Errorf("读取单据序号: %w", err)
	}

	orderNo := fmt.Sprintf("PO%s-%04d", strings.ReplaceAll(bizDate, "-", ""), seq)

	// ---- 3) 写表头 ----
	// status 走默认值 0（草稿），total_amount 先留 0，等明细写完再汇总，
	// 避免"先算合计再写明细"时两边不一致。
	res, err := tx.ExecContext(ctx, `
		INSERT INTO purchase_orders (order_no, supplier_id, status, remark, created_by)
		VALUES (?, ?, ?, ?, 'system')`, orderNo, p.SupplierID, StatusDraft, p.Remark)
	if err != nil {
		return 0, "", fmt.Errorf("写入采购订单: %w", err)
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		return 0, "", fmt.Errorf("获取采购订单 ID: %w", err)
	}

	// ---- 4) 写明细 ----
	for i, line := range p.Lines {
		// 读取商品快照：编码、名称、单位在下单瞬间固定下来。
		var sku, name, unit string
		var status int
		err := tx.QueryRowContext(ctx, `SELECT sku, name, unit, status FROM products WHERE id = ?`, line.ProductID).
			Scan(&sku, &name, &unit, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, "", ErrProductUnavailable
		}
		if err != nil {
			return 0, "", fmt.Errorf("查询商品 %d: %w", line.ProductID, err)
		}
		if status != 1 {
			return 0, "", ErrProductUnavailable
		}

		// amount 由 MySQL 用 DECIMAL 计算：ROUND(quantity * unit_price, 2)。
		// 之所以不交给 Go 算：Go 里没有原生定点数，用 float64 算 0.1*3 会得到 0.30000000000000004；
		// 让"最懂十进制"的那一层（数据库 DECIMAL）来算，误差为零。
		// 代价是金额规则藏在 SQL 里、单测不便 —— 这是本项目明确接受的取舍。
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO purchase_order_items
				(order_id, line_no, product_id, product_sku, product_name, unit, quantity, unit_price, amount)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ROUND(? * ?, 2))`,
			orderID, i+1, line.ProductID, sku, name, unit,
			line.Quantity, line.UnitPrice, line.Quantity, line.UnitPrice); err != nil {
			return 0, "", fmt.Errorf("写入单据明细: %w", err)
		}
	}

	// ---- 5) 回填合计 ----
	// 用 SUM(amount) 汇总已经写入的行金额，而不是在 Go 里累加字符串，
	// 这样"合计 = 明细之和"天然成立，不会出现汇总口径不一致。
	if _, err := tx.ExecContext(ctx, `
		UPDATE purchase_orders
		SET total_amount = (SELECT COALESCE(SUM(amount), 0) FROM purchase_order_items WHERE order_id = ?)
		WHERE id = ?`, orderID, orderID); err != nil {
		return 0, "", fmt.Errorf("汇总单据金额: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, "", fmt.Errorf("提交事务: %w", err)
	}
	return orderID, orderNo, nil
}

const listSQL = `
SELECT o.id, o.order_no, o.supplier_id, s.name, o.status, o.total_amount, o.remark, o.created_at
FROM purchase_orders o
JOIN suppliers s ON s.id = o.supplier_id
ORDER BY o.id DESC
LIMIT ?`

// List 返回最近的采购订单（含所有状态）。
func (r *Repo) List(ctx context.Context, limit int) ([]Order, error) {
	rows, err := r.db.QueryContext(ctx, listSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("查询采购订单列表: %w", err)
	}
	defer rows.Close()

	orders := make([]Order, 0, 16)
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.OrderNo, &o.SupplierID, &o.SupplierName,
			&o.Status, &o.TotalAmount, &o.Remark, &o.CreatedAt); err != nil {
			return nil, fmt.Errorf("读取采购订单行: %w", err)
		}
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历采购订单结果集: %w", err)
	}
	return orders, nil
}

// Get 按 ID 读取单张采购订单。
func (r *Repo) Get(ctx context.Context, id int64) (Order, error) {
	var o Order
	err := r.db.QueryRowContext(ctx, `
		SELECT o.id, o.order_no, o.supplier_id, s.name, o.status, o.total_amount, o.remark, o.created_at
		FROM purchase_orders o
		JOIN suppliers s ON s.id = o.supplier_id
		WHERE o.id = ?`, id).
		Scan(&o.ID, &o.OrderNo, &o.SupplierID, &o.SupplierName,
			&o.Status, &o.TotalAmount, &o.Remark, &o.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("查询采购订单: %w", err)
	}
	return o, nil
}

// Items 返回某张订单的全部明细，按行号排序。
func (r *Repo) Items(ctx context.Context, orderID int64) ([]Item, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, line_no, product_id, product_sku, product_name, unit, quantity, unit_price, amount
		FROM purchase_order_items
		WHERE order_id = ?
		ORDER BY line_no`, orderID)
	if err != nil {
		return nil, fmt.Errorf("查询采购订单明细: %w", err)
	}
	defer rows.Close()

	items := make([]Item, 0, 8)
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.LineNo, &it.ProductID, &it.ProductSKU,
			&it.ProductName, &it.Unit, &it.Quantity, &it.UnitPrice, &it.Amount); err != nil {
			return nil, fmt.Errorf("读取采购订单明细行: %w", err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历采购订单明细: %w", err)
	}
	return items, nil
}

// EnabledProducts 供新建订单的下拉框使用：只列出启用商品。
func (r *Repo) EnabledProducts(ctx context.Context, limit int) ([]ProductOption, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, sku, name, unit, purchase_price
		FROM products WHERE status = 1
		ORDER BY sku LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询可选商品: %w", err)
	}
	defer rows.Close()

	items := make([]ProductOption, 0, 16)
	for rows.Next() {
		var p ProductOption
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.Unit, &p.PurchasePrice); err != nil {
			return nil, fmt.Errorf("读取可选商品行: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历可选商品: %w", err)
	}
	return items, nil
}

// EnabledSuppliers 供新建订单的下拉框使用：只列出启用供应商。
func (r *Repo) EnabledSuppliers(ctx context.Context, limit int) ([]SupplierOption, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, code, name FROM suppliers WHERE status = 1 ORDER BY code LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询可选供应商: %w", err)
	}
	defer rows.Close()

	items := make([]SupplierOption, 0, 16)
	for rows.Next() {
		var s SupplierOption
		if err := rows.Scan(&s.ID, &s.Code, &s.Name); err != nil {
			return nil, fmt.Errorf("读取可选供应商行: %w", err)
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历可选供应商: %w", err)
	}
	return items, nil
}
