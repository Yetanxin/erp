package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Yetanxin/erp/internal/docno"
)

// docTypePayment 对应 doc_no_seq.doc_type（付款单）。
const docTypePayment = "PY"

// Repo 负责财务域的读写。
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

const paymentsSQL = `
SELECT p.id, p.payment_no, s.name,
       p.amount, p.settled_amount, (p.amount - p.settled_amount) AS unsettled,
       p.paid_at, p.method, p.status, p.created_by, p.created_at
FROM payments p
JOIN suppliers s ON s.id = p.supplier_id
ORDER BY p.id DESC
LIMIT ?`

// Payments 返回最近的付款单。
func (r *Repo) Payments(ctx context.Context, limit int) ([]Payment, error) {
	rows, err := r.db.QueryContext(ctx, paymentsSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("查询付款单: %w", err)
	}
	defer rows.Close()

	items := make([]Payment, 0, 16)
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.ID, &p.PaymentNo, &p.SupplierName,
			&p.Amount, &p.SettledAmount, &p.Unsettled,
			&p.PaidAt, &p.Method, &p.Status, &p.CreatedBy, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("读取付款单行: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历付款单: %w", err)
	}
	return items, nil
}

// EnabledSuppliers 供付款表单的下拉框使用。
func (r *Repo) EnabledSuppliers(ctx context.Context, limit int) ([]SupplierOption, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, code, name FROM suppliers WHERE status = 1 ORDER BY code LIMIT ?`, limit)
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

// CreatePayment 在一个事务里完成"校验供应商 → 校验欠款够不够 → 取号 → 写付款单"。
//
// 关键校验：付款金额不能超过该供应商**当前未结应付合计**。
// 理由：V1.0 不支持预付款（手册明确排除），付出去的钱必须有对应的欠款可冲抵，
// 否则就会产生"多付给供应商一笔钱"的账务，需要"预付账款"科目才能表达，
// 而本项目不做科目体系。
//
// 金额比较交给数据库：DECIMAL 之间比较精确，Go 侧只接收布尔结果。
func (r *Repo) CreatePayment(ctx context.Context, p PaymentParams) (string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("开启事务: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var supplierStatus int
	err = tx.QueryRowContext(ctx, `SELECT status FROM suppliers WHERE id = ?`, p.SupplierID).Scan(&supplierStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSupplierUnavailable
	}
	if err != nil {
		return "", fmt.Errorf("查询供应商: %w", err)
	}
	if supplierStatus != 1 {
		return "", ErrSupplierUnavailable
	}

	// 一条查询同时拿到"未结合计"和"够不够"，避免两次往返。
	var outstanding string
	var enough bool
	if err := tx.QueryRowContext(ctx, `
		SELECT CAST(COALESCE(SUM(amount - settled_amount), 0) AS CHAR) AS outstanding,
		       (COALESCE(SUM(amount - settled_amount), 0) >= ?) AS enough
		FROM accounts_payable
		WHERE supplier_id = ? AND status <> ?`,
		p.Amount, p.SupplierID, PayableSettled).Scan(&outstanding, &enough); err != nil {
		return "", fmt.Errorf("统计未结应付: %w", err)
	}
	if !enough {
		return "", fmt.Errorf("%w：当前未结应付合计 %s", ErrAmountExceedsDebt, outstanding)
	}

	createdBy := p.CreatedBy
	if createdBy == "" {
		createdBy = "system"
	}

	paymentNo, err := docno.Next(ctx, tx, docTypePayment)
	if err != nil {
		return "", err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO payments (payment_no, supplier_id, amount, paid_at, method, remark, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		paymentNo, p.SupplierID, p.Amount, p.PaidAt, p.Method, p.Remark, createdBy); err != nil {
		return "", fmt.Errorf("写入付款单: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("提交事务: %w", err)
	}
	return paymentNo, nil
}
