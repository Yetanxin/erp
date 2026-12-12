package finance

import (
	"context"
	"database/sql"
	"fmt"
)

// Repo 负责财务相关的读查询。
type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

// payablesSQL 连表带出供应商名称与来源入库单号。
//
// 未结金额用 `amount - settled_amount` 现算，而不是单独存一列：
// 存两列就有"两个字段不一致"的风险，算出来则永远一致。
const payablesSQL = `
SELECT a.id, a.payable_no, s.name, r.receipt_no,
       a.amount, a.settled_amount, (a.amount - a.settled_amount) AS outstanding,
       a.status, a.created_at
FROM accounts_payable a
JOIN suppliers s         ON s.id = a.supplier_id
JOIN purchase_receipts r ON r.id = a.receipt_id
ORDER BY a.id DESC
LIMIT ?`

// Payables 返回最近的应付单。
func (r *Repo) Payables(ctx context.Context, limit int) ([]Payable, error) {
	rows, err := r.db.QueryContext(ctx, payablesSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("查询应付账款: %w", err)
	}
	defer rows.Close()

	items := make([]Payable, 0, 16)
	for rows.Next() {
		var p Payable
		if err := rows.Scan(&p.ID, &p.PayableNo, &p.SupplierName, &p.ReceiptNo,
			&p.Amount, &p.SettledAmount, &p.Outstanding, &p.Status, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("读取应付账款行: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历应付账款: %w", err)
	}
	return items, nil
}
