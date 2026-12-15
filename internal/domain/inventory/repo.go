package inventory

import (
	"context"
	"database/sql"
	"fmt"
)

// Repo 只负责库存相关的读查询。
type Repo struct {
	dbOf func(context.Context) *sql.DB
}

func NewRepo(dbOf func(context.Context) *sql.DB) *Repo {
	return &Repo{dbOf: dbOf}
}

func (r *Repo) db(ctx context.Context) *sql.DB { return r.dbOf(ctx) }

// balancesSQL 连表带出商品与仓库信息，顺便在数据库里判断是否低于安全库存。
//
// 注意 `b.quantity < p.safety_stock` 是 DECIMAL 之间比较，精确且顺手，
// 不需要把两个数字搬到 Go 里再比。
const balancesSQL = `
SELECT b.id, w.name, p.sku, p.name, p.unit, b.quantity, p.safety_stock,
       (b.quantity < p.safety_stock) AS low_stock, b.updated_at
FROM inventory_balances b
JOIN products p   ON p.id = b.product_id
JOIN warehouses w ON w.id = b.warehouse_id
ORDER BY p.sku
LIMIT ?`

// Balances 返回库存余额列表。
func (r *Repo) Balances(ctx context.Context, limit int) ([]Balance, error) {
	rows, err := r.db(ctx).QueryContext(ctx, balancesSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("查询库存余额: %w", err)
	}
	defer rows.Close()

	items := make([]Balance, 0, 16)
	for rows.Next() {
		var b Balance
		if err := rows.Scan(&b.ID, &b.WarehouseName, &b.SKU, &b.Name, &b.Unit,
			&b.Quantity, &b.SafetyStock, &b.LowStock, &b.UpdatedAt); err != nil {
			return nil, fmt.Errorf("读取库存余额行: %w", err)
		}
		items = append(items, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历库存余额: %w", err)
	}
	return items, nil
}

// movementsSQL 取最近的流水。
// 按 id 倒序（等价于按发生顺序倒序），并利用 idx_inv_move_product 之外的
// 主键顺序扫描；数据量大时应改成按时间范围过滤，而不是简单 LIMIT。
const movementsSQL = `
SELECT m.id, m.created_at, p.sku, p.name, m.biz_type, m.biz_no,
       m.quantity_delta, m.balance_after, (m.quantity_delta > 0) AS inbound
FROM inventory_movements m
JOIN products p ON p.id = m.product_id
ORDER BY m.id DESC
LIMIT ?`

// Movements 返回最近的库存流水。
func (r *Repo) Movements(ctx context.Context, limit int) ([]Movement, error) {
	rows, err := r.db(ctx).QueryContext(ctx, movementsSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("查询库存流水: %w", err)
	}
	defer rows.Close()

	items := make([]Movement, 0, 32)
	for rows.Next() {
		var m Movement
		if err := rows.Scan(&m.ID, &m.CreatedAt, &m.SKU, &m.Name, &m.BizType,
			&m.BizNo, &m.QuantityDelta, &m.BalanceAfter, &m.Inbound); err != nil {
			return nil, fmt.Errorf("读取库存流水行: %w", err)
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历库存流水: %w", err)
	}
	return items, nil
}
