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
	// ErrNotDraft / ErrNotApproved 是"状态机不允许该操作"。
	// 状态机校验必须放在后端：前端按钮可以隐藏，但直接构造请求依然能触发。
	ErrNotDraft    = errors.New("当前状态不允许审核")
	ErrNotApproved = errors.New("当前状态不允许入库")
)

// doc_no_seq.doc_type 取值。
const (
	docTypePurchaseOrder   = "PO"
	docTypePurchaseReceipt = "PR"
	docTypePayable         = "AP"
)

// 应付单初始状态：新建即"未结清"（还没收到任何付款）。
const payableStatusUnsettled = 0

// defaultWarehouseID 是 V1.0 固定的默认仓库（见 0004 迁移里的 warehouses 记录）。
const defaultWarehouseID = 1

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
	CreatedBy  string // 当前登录用户名，来自会话而非表单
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
	orderNo, err := nextDocNo(ctx, tx, docTypePurchaseOrder)
	if err != nil {
		return 0, "", err
	}

	// ---- 3) 写表头 ----
	// status 走默认值 0（草稿），total_amount 先留 0，等明细写完再汇总，
	// 避免"先算合计再写明细"时两边不一致。
	createdBy := p.CreatedBy
	if createdBy == "" {
		createdBy = "system"
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO purchase_orders (order_no, supplier_id, status, remark, created_by)
		VALUES (?, ?, ?, ?, ?)`, orderNo, p.SupplierID, StatusDraft, p.Remark, createdBy)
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
SELECT o.id, o.order_no, o.supplier_id, s.name, o.status, o.total_amount, o.remark, o.created_by, o.created_at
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
			&o.Status, &o.TotalAmount, &o.Remark, &o.CreatedBy, &o.CreatedAt); err != nil {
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
		SELECT o.id, o.order_no, o.supplier_id, s.name, o.status, o.total_amount, o.remark, o.created_by, o.created_at
		FROM purchase_orders o
		JOIN suppliers s ON s.id = o.supplier_id
		WHERE o.id = ?`, id).
		Scan(&o.ID, &o.OrderNo, &o.SupplierID, &o.SupplierName,
			&o.Status, &o.TotalAmount, &o.Remark, &o.CreatedBy, &o.CreatedAt)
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

// nextDocNo 在事务内分配单号，格式：<前缀><yyyyMMdd>-<4 位当日序号>。
//
// 这里是全项目唯一的"取号"实现，采购订单（PO）和采购入库单（PR）共用，
// 以后销售订单（SO）也直接调用即可。
//
// 串行化原理见调用处注释：UPDATE 持有行锁直到事务提交，
// 并发的第二个请求会在这一句上等待，因此不会拿到相同序号。
func nextDocNo(ctx context.Context, tx *sql.Tx, docType string) (string, error) {
	bizDate := time.Now().Format("2006-01-02")

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO doc_no_seq (doc_type, biz_date, seq) VALUES (?, ?, 1)
		ON DUPLICATE KEY UPDATE seq = seq + 1`, docType, bizDate); err != nil {
		return "", fmt.Errorf("分配单据序号: %w", err)
	}

	var seq int64
	if err := tx.QueryRowContext(ctx, `
		SELECT seq FROM doc_no_seq WHERE doc_type = ? AND biz_date = ?`,
		docType, bizDate).Scan(&seq); err != nil {
		return "", fmt.Errorf("读取单据序号: %w", err)
	}

	return fmt.Sprintf("%s%s-%04d", docType, strings.ReplaceAll(bizDate, "-", ""), seq), nil
}

// Approve 把采购订单从"草稿"改为"已审核"。
//
// 审核前额外确认"供应商与商品仍然是启用状态"：
// 单据可能是几天前建的，期间供应商被停用了；此时放行审核，
// 到入库环节才失败，用户会以为是系统坏了。提前拦住，提示更准确。
func (r *Repo) Approve(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启事务: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// FOR UPDATE 锁住这一行：两个人同时点"审核"时，
	// 后一个会等前一个提交，读到的最新状态是"已审核"，于是得到 ErrNotDraft，
	// 而不是两边都以为自己是第一个。
	var status int
	var supplierID int64
	err = tx.QueryRowContext(ctx, `
		SELECT status, supplier_id FROM purchase_orders WHERE id = ? FOR UPDATE`, id).
		Scan(&status, &supplierID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("查询采购订单: %w", err)
	}
	if status != StatusDraft {
		return ErrNotDraft
	}

	var supplierStatus int
	if err := tx.QueryRowContext(ctx, `SELECT status FROM suppliers WHERE id = ?`, supplierID).
		Scan(&supplierStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSupplierUnavailable
		}
		return fmt.Errorf("查询供应商: %w", err)
	}
	if supplierStatus != 1 {
		return ErrSupplierUnavailable
	}

	// 一条 SQL 判断"是否存在已停用的商品"，比逐行查询少很多往返。
	var blocked int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM purchase_order_items i
		JOIN products p ON p.id = i.product_id
		WHERE i.order_id = ? AND p.status <> 1`, id).Scan(&blocked); err != nil {
		return fmt.Errorf("校验商品状态: %w", err)
	}
	if blocked > 0 {
		return ErrProductUnavailable
	}

	if _, err := tx.ExecContext(ctx, `UPDATE purchase_orders SET status = ? WHERE id = ?`,
		StatusApproved, id); err != nil {
		return fmt.Errorf("更新采购订单状态: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交事务: %w", err)
	}
	return nil
}

// Receive 确认入库，返回入库单号。
//
// 一个事务内完成 5 件事：
//  1. 校验订单状态为"已审核"；
//  2. 生成入库单（单号 + 表头 + 明细）；
//  3. 增加库存余额（有则累加、无则插入）；
//  4. 写库存流水（带变动后余额快照）；
//  5. 订单状态改为"已完成"。
//
// 任何一步失败都必须整体回滚：绝不能出现"库存加了但订单还是已审核"的半成品。
func (r *Repo) Receive(ctx context.Context, id int64, createdBy string) (string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("开启事务: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if createdBy == "" {
		createdBy = "system"
	}

	var status int
	var supplierID int64
	var orderNo, totalAmount string
	err = tx.QueryRowContext(ctx, `
		SELECT status, supplier_id, order_no, total_amount
		FROM purchase_orders WHERE id = ? FOR UPDATE`, id).
		Scan(&status, &supplierID, &orderNo, &totalAmount)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("查询采购订单: %w", err)
	}
	if status != StatusApproved {
		// 注意：这里不校验商品是否启用。
		// 货已经到仓库了，商品主数据被停用并不改变"货已经到了"这个事实；
		// 此时拒绝入库只会造成账实不符，正确做法是先入库、再停用商品。
		return "", ErrNotApproved
	}

	// 读出订单明细（快照列直接沿用，保证入库单与原单内容一致）。
	type orderLine struct {
		LineNo   int
		ProductID int64
		SKU       string
		Name      string
		Unit      string
		Quantity  string
		UnitPrice string
		Amount    string
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT line_no, product_id, product_sku, product_name, unit, quantity, unit_price, amount
		FROM purchase_order_items WHERE order_id = ? ORDER BY line_no`, id)
	if err != nil {
		return "", fmt.Errorf("查询订单明细: %w", err)
	}
	lines := make([]orderLine, 0, 8)
	for rows.Next() {
		var l orderLine
		if err := rows.Scan(&l.LineNo, &l.ProductID, &l.SKU, &l.Name, &l.Unit,
			&l.Quantity, &l.UnitPrice, &l.Amount); err != nil {
			rows.Close()
			return "", fmt.Errorf("读取订单明细: %w", err)
		}
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", fmt.Errorf("遍历订单明细: %w", err)
	}
	rows.Close()

	if len(lines) == 0 {
		return "", fmt.Errorf("订单 %s 没有明细，无法入库", orderNo)
	}

	receiptNo, err := nextDocNo(ctx, tx, docTypePurchaseReceipt)
	if err != nil {
		return "", err
	}

	res, err := tx.ExecContext(ctx, `
		INSERT INTO purchase_receipts
			(receipt_no, order_id, supplier_id, warehouse_id, status, total_amount, created_by)
		VALUES (?, ?, ?, ?, 1, ?, ?)`,
		receiptNo, id, supplierID, defaultWarehouseID, totalAmount, createdBy)
	if err != nil {
		return "", fmt.Errorf("写入入库单: %w", err)
	}
	receiptID, err := res.LastInsertId()
	if err != nil {
		return "", fmt.Errorf("获取入库单 ID: %w", err)
	}

	for i, l := range lines {
		// 4.1 入库单明细
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO purchase_receipt_items
				(receipt_id, line_no, product_id, product_sku, product_name, unit, quantity, unit_price, amount)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			receiptID, i+1, l.ProductID, l.SKU, l.Name, l.Unit, l.Quantity, l.UnitPrice, l.Amount); err != nil {
			return "", fmt.Errorf("写入入库单明细: %w", err)
		}

		// 4.2 库存余额 upsert
		// ON DUPLICATE KEY UPDATE 命中唯一键 (warehouse_id, product_id)：
		// 该商品首次入库时插一行，之后每次入库都在原数量上累加，一句 SQL 搞定。
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO inventory_balances (warehouse_id, product_id, quantity)
			VALUES (?, ?, ?)
			ON DUPLICATE KEY UPDATE quantity = quantity + VALUES(quantity)`,
			defaultWarehouseID, l.ProductID, l.Quantity); err != nil {
			return "", fmt.Errorf("更新库存余额: %w", err)
		}

		// 4.3 读回变动后的余额，作为流水的快照。
		// 同一个事务内可以读到自己刚才的修改，不需要额外加锁。
		var balance string
		if err := tx.QueryRowContext(ctx, `
			SELECT quantity FROM inventory_balances WHERE warehouse_id = ? AND product_id = ?`,
			defaultWarehouseID, l.ProductID).Scan(&balance); err != nil {
			return "", fmt.Errorf("读取库存余额: %w", err)
		}

		// 4.4 库存流水（入库为正）
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO inventory_movements
				(warehouse_id, product_id, biz_type, biz_id, biz_no, quantity_delta, balance_after)
			VALUES (?, ?, 'PURCHASE_IN', ?, ?, ?, ?)`,
			defaultWarehouseID, l.ProductID, receiptID, receiptNo, l.Quantity, balance); err != nil {
			return "", fmt.Errorf("写入库存流水: %w", err)
		}
	}

	// 5) 生成应付账款
	// 与入库在同一个事务里完成：货收了就欠钱，这两件事不能只成一件。
	// 金额直接取订单/入库单金额（totalAmount），保证"应付 = 入库金额"。
	payableNo, err := nextDocNo(ctx, tx, docTypePayable)
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO accounts_payable (payable_no, supplier_id, receipt_id, order_id, amount, status)
		VALUES (?, ?, ?, ?, ?, ?)`,
		payableNo, supplierID, receiptID, id, totalAmount, payableStatusUnsettled); err != nil {
		return "", fmt.Errorf("生成应付账款: %w", err)
	}

	// 6) 订单完结
	if _, err := tx.ExecContext(ctx, `UPDATE purchase_orders SET status = ? WHERE id = ?`,
		StatusCompleted, id); err != nil {
		return "", fmt.Errorf("更新采购订单状态: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("提交事务: %w", err)
	}
	return receiptNo, nil
}

// ReceiptByOrder 查询某张订单对应的入库单及其应付单号（没有则 Found=false）。
func (r *Repo) ReceiptByOrder(ctx context.Context, orderID int64) (ReceiptInfo, error) {
	var info ReceiptInfo
	// LEFT JOIN 应付表：入库单一定存在时才可能没有应付（本轮之后不会），
	// 用 LEFT JOIN 是为了兼容"入库已完成但应付还没生成"的历史数据。
	err := r.db.QueryRowContext(ctx, `
		SELECT r.id, r.receipt_no, COALESCE(a.payable_no, ''), r.created_at
		FROM purchase_receipts r
		LEFT JOIN accounts_payable a ON a.receipt_id = r.id
		WHERE r.order_id = ?`, orderID).
		Scan(&info.ID, &info.ReceiptNo, &info.PayableNo, &info.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ReceiptInfo{}, nil
	}
	if err != nil {
		return ReceiptInfo{}, fmt.Errorf("查询入库单: %w", err)
	}
	info.Found = true
	return info, nil
}
