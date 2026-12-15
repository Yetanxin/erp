package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Yetanxin/erp/internal/platform/docno"
)

// docTypePayment 对应 doc_no_seq.doc_type（付款单）。
const docTypePayment = "PY"

// Repo 负责财务域的读写。
type Repo struct {
	dbOf func(context.Context) *sql.DB
}

func NewRepo(dbOf func(context.Context) *sql.DB) *Repo {
	return &Repo{dbOf: dbOf}
}

func (r *Repo) db(ctx context.Context) *sql.DB { return r.dbOf(ctx) }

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
	rows, err := r.db(ctx).QueryContext(ctx, payablesSQL, limit)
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
SELECT p.id, p.payment_no, p.supplier_id, s.name,
       p.amount, p.settled_amount, (p.amount - p.settled_amount) AS unsettled,
       p.paid_at, p.method, p.status, p.created_by, p.created_at,
       (p.status = 1 AND (p.amount - p.settled_amount) > 0) AS can_write_off
FROM payments p
JOIN suppliers s ON s.id = p.supplier_id
ORDER BY p.id DESC
LIMIT ?`

// Payments 返回最近的付款单。
func (r *Repo) Payments(ctx context.Context, limit int) ([]Payment, error) {
	rows, err := r.db(ctx).QueryContext(ctx, paymentsSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("查询付款单: %w", err)
	}
	defer rows.Close()

	items := make([]Payment, 0, 16)
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.ID, &p.PaymentNo, &p.SupplierID, &p.SupplierName,
			&p.Amount, &p.SettledAmount, &p.Unsettled,
			&p.PaidAt, &p.Method, &p.Status, &p.CreatedBy, &p.CreatedAt,
			&p.CanWriteOff); err != nil {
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
	rows, err := r.db(ctx).QueryContext(ctx,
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
	tx, err := r.db(ctx).BeginTx(ctx, nil)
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

// PaymentByID 读取单张付款单（核销页需要它的供应商与未核销余额）。
func (r *Repo) PaymentByID(ctx context.Context, id int64) (Payment, error) {
	var p Payment
	err := r.db(ctx).QueryRowContext(ctx, `
		SELECT p.id, p.payment_no, p.supplier_id, s.name,
		       p.amount, p.settled_amount, (p.amount - p.settled_amount) AS unsettled,
		       p.paid_at, p.method, p.status, p.created_by, p.created_at,
		       (p.status = 1 AND (p.amount - p.settled_amount) > 0) AS can_write_off
		FROM payments p
		JOIN suppliers s ON s.id = p.supplier_id
		WHERE p.id = ?`, id).
		Scan(&p.ID, &p.PaymentNo, &p.SupplierID, &p.SupplierName,
			&p.Amount, &p.SettledAmount, &p.Unsettled,
			&p.PaidAt, &p.Method, &p.Status, &p.CreatedBy, &p.CreatedAt, &p.CanWriteOff)
	if errors.Is(err, sql.ErrNoRows) {
		return Payment{}, ErrPaymentNotOpen
	}
	if err != nil {
		return Payment{}, fmt.Errorf("查询付款单: %w", err)
	}
	return p, nil
}

// OpenPayables 返回某供应商**未结清**的应付单，供核销时选择。
func (r *Repo) OpenPayables(ctx context.Context, supplierID int64, limit int) ([]Payable, error) {
	rows, err := r.db(ctx).QueryContext(ctx, `
		SELECT a.id, a.payable_no, s.name, r.receipt_no,
		       a.amount, a.settled_amount, (a.amount - a.settled_amount) AS outstanding,
		       a.status, a.created_at
		FROM accounts_payable a
		JOIN suppliers s         ON s.id = a.supplier_id
		JOIN purchase_receipts r ON r.id = a.receipt_id
		WHERE a.supplier_id = ? AND a.status <> ?
		ORDER BY a.id
		LIMIT ?`, supplierID, PayableSettled, limit)
	if err != nil {
		return nil, fmt.Errorf("查询未结应付: %w", err)
	}
	defer rows.Close()

	items := make([]Payable, 0, 8)
	for rows.Next() {
		var p Payable
		if err := rows.Scan(&p.ID, &p.PayableNo, &p.SupplierName, &p.ReceiptNo,
			&p.Amount, &p.SettledAmount, &p.Outstanding, &p.Status, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("读取未结应付行: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历未结应付: %w", err)
	}
	return items, nil
}

// CreateWriteOff 执行核销：写分配明细 + 回填两边已核销金额 + 重算应付状态。
//
// 一整个事务完成，理由同入库：任何一步失败都会造成"钱分配了但账单没结"或反之。
//
// 所有金额比较都用 SQL 的 DECIMAL 完成，Go 侧只处理字符串与布尔值：
// 这正是本项目反复强调的"不要让浮点数碰钱"。
func (r *Repo) CreateWriteOff(ctx context.Context, paymentID int64, lines []WriteOffLine, createdBy string) (string, error) {
	if len(lines) == 0 {
		return "", ErrNoWriteOffLines
	}

	if createdBy == "" {
		createdBy = "system"
	}

	tx, err := r.db(ctx).BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("开启事务: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// 1) 锁住付款单，拿到供应商与剩余可核销金额
	var supplierID int64
	var status int
	var remaining string
	err = tx.QueryRowContext(ctx, `
		SELECT supplier_id, status, CAST(amount - settled_amount AS CHAR)
		FROM payments WHERE id = ? FOR UPDATE`, paymentID).
		Scan(&supplierID, &status, &remaining)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrPaymentNotOpen
	}
	if err != nil {
		return "", fmt.Errorf("查询付款单: %w", err)
	}
	if status != PaymentValid {
		return "", ErrPaymentNotOpen
	}

	// 记下插入前的最大明细 ID，用于事后只统计"本次新增"的金额。
	var lastDetailID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(id), 0) FROM write_off_details WHERE payment_id = ?`, paymentID).
		Scan(&lastDetailID); err != nil {
		return "", fmt.Errorf("读取核销明细序号: %w", err)
	}

	// 2) 逐条校验应付单：必须属于同一供应商、未结清、且本次分配不超过其余额
	for _, line := range lines {
		var pSupplierID int64
		var pStatus int
		var enough bool
		err := tx.QueryRowContext(ctx, `
			SELECT supplier_id, status, ((amount - settled_amount) >= CAST(? AS DECIMAL(14,2))) AS enough
			FROM accounts_payable WHERE id = ? FOR UPDATE`, line.Amount, line.PayableID).
			Scan(&pSupplierID, &pStatus, &enough)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrPayableNotOpen
		}
		if err != nil {
			return "", fmt.Errorf("查询应付单: %w", err)
		}
		if pSupplierID != supplierID || pStatus == PayableSettled {
			return "", ErrPayableNotOpen
		}
		if !enough {
			return "", ErrAllocExceedsPayable
		}

		// 每次核销都插一条新明细（不加唯一键，允许对同一张应付多次核销）。
		// 重复提交不会造成重复记账：额度校验会挡住第二次。
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO write_off_details (payment_id, payable_id, amount, created_by)
			VALUES (?, ?, ?, ?)`, paymentID, line.PayableID, line.Amount, createdBy); err != nil {
			return "", fmt.Errorf("写入核销明细: %w", err)
		}
	}

	// 3) 合计校验：这张付款单的**所有**核销明细之和不能超过付款总额。
	//
	// 注意这里比的是 payments.amount（总额），不是"剩余可核销"：
	// 之前的核销已经把金额计入 settled_amount，如果拿"所有明细之和"去比"剩余"，
	// 历史部分就被重复扣了一次，第二次核销必然误报超额。
	// 因为 settled_amount 恒等于明细之和，所以"明细之和 ≤ 总额"与
	// "本次新增 ≤ 剩余"是等价的约束。
	var total string
	var within bool
	if err := tx.QueryRowContext(ctx, `
		SELECT CAST(COALESCE(SUM(amount), 0) AS CHAR),
		       (COALESCE(SUM(amount), 0) <= (SELECT amount FROM payments WHERE id = ?))
		FROM write_off_details WHERE payment_id = ?`, paymentID, paymentID).
		Scan(&total, &within); err != nil {
		return "", fmt.Errorf("汇总核销金额: %w", err)
	}
	if !within {
		return "", fmt.Errorf("%w：当前已核销 %s，本次后合计 %s，付款总额不允许被超过",
			ErrAllocExceedsPayment, remaining, total)
	}

	// 4) 回填应付单的已核销金额，**只加本次新增的明细**（id > lastDetailID）。
	//
	// 这里踩过一次坑：原来条件只写了 payment_id/payable_id，结果第二次核销时
	// 把历史明细又加了一遍，settled_amount 变成 16.88（总额 11.88）——账直接算错。
	// 凡是"累加型回填"，子查询必须限定到本批次，否则重复计算。
	if _, err := tx.ExecContext(ctx, `
		UPDATE accounts_payable a
		SET a.settled_amount = a.settled_amount + (
			SELECT COALESCE(SUM(w.amount), 0) FROM write_off_details w
			WHERE w.payment_id = ? AND w.payable_id = a.id AND w.id > ?)
		WHERE a.id IN (SELECT payable_id FROM write_off_details WHERE payment_id = ? AND id > ?)`,
		paymentID, lastDetailID, paymentID, lastDetailID); err != nil {
		return "", fmt.Errorf("更新应付已核销金额: %w", err)
	}

	// 5) 重算应付状态（未结清/部分结清/已结清）。
	//    单独一条 UPDATE 而不是和金额更新写在一起：
	//    同一条 UPDATE 里既有"引用旧值"又有"引用新值"的语义容易踩坑，
	//    拆开写虽然多一次往返，但行为一目了然。
	if _, err := tx.ExecContext(ctx, `
		UPDATE accounts_payable
		SET status = CASE
			WHEN settled_amount >= amount THEN 2
			WHEN settled_amount > 0 THEN 1
			ELSE 0
		END
		WHERE id IN (SELECT payable_id FROM write_off_details WHERE payment_id = ?)`,
		paymentID); err != nil {
		return "", fmt.Errorf("更新应付状态: %w", err)
	}

	// 6) 回填付款单的已核销金额（同样只加本次新增）
	if _, err := tx.ExecContext(ctx, `
		UPDATE payments
		SET settled_amount = settled_amount + (
			SELECT COALESCE(SUM(amount), 0) FROM write_off_details
			WHERE payment_id = ? AND id > ?)
		WHERE id = ?`, paymentID, lastDetailID, paymentID); err != nil {
		return "", fmt.Errorf("更新付款已核销金额: %w", err)
	}

	// 6.5) 自检：核销后任何一侧的已核销金额都不能超过原始金额。
	// 这类"内部一致性断言"成本极低（两条 SELECT），却能在提交前挡住算错的账。
	var inconsistent int
	if err := tx.QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM payments WHERE id = ? AND settled_amount > amount)
		  + (SELECT COUNT(*) FROM accounts_payable
		     WHERE id IN (SELECT payable_id FROM write_off_details WHERE payment_id = ? AND id > ?)
		       AND settled_amount > amount)`,
		paymentID, paymentID, lastDetailID).Scan(&inconsistent); err != nil {
		return "", fmt.Errorf("核销一致性自检: %w", err)
	}
	if inconsistent > 0 {
		return "", fmt.Errorf("核销后金额超过原始金额，已回滚（内部一致性校验失败）")
	}

	// 7) 本次新增的金额（只算 id 大于插入前最大值的明细），用于日志与页面提示。
	var batchTotal string
	if err := tx.QueryRowContext(ctx, `
		SELECT CAST(COALESCE(SUM(amount), 0) AS CHAR)
		FROM write_off_details WHERE payment_id = ? AND id > ?`, paymentID, lastDetailID).
		Scan(&batchTotal); err != nil {
		return "", fmt.Errorf("统计本次核销金额: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("提交事务: %w", err)
	}
	return batchTotal, nil
}
