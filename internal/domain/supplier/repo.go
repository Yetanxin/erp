package supplier

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
)

// Repo 只负责 suppliers 表的读写。
type Repo struct {
	dbOf func(context.Context) *sql.DB
}

func NewRepo(dbOf func(context.Context) *sql.DB) *Repo {
	return &Repo{dbOf: dbOf}
}

func (r *Repo) db(ctx context.Context) *sql.DB { return r.dbOf(ctx) }

const listSQL = `
SELECT id, code, name, contact, phone, address, remark, status
FROM suppliers
ORDER BY id DESC
LIMIT ?`

// List 返回最近的 limit 条供应商（含已停用，便于排查历史单据）。
func (r *Repo) List(ctx context.Context, limit int) ([]Supplier, error) {
	rows, err := r.db(ctx).QueryContext(ctx, listSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("查询供应商列表: %w", err)
	}
	// 必须关闭：rows 持有池中的一条连接。
	defer rows.Close()

	suppliers := make([]Supplier, 0, 16)
	for rows.Next() {
		var s Supplier
		if err := rows.Scan(&s.ID, &s.Code, &s.Name, &s.Contact, &s.Phone, &s.Address, &s.Remark, &s.Status); err != nil {
			return nil, fmt.Errorf("读取供应商行: %w", err)
		}
		suppliers = append(suppliers, s)
	}
	// Next() 返回 false 不代表一定读完了，必须用 Err() 区分"读完"与"出错"。
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历供应商结果集: %w", err)
	}

	return suppliers, nil
}

const insertSQL = `
INSERT INTO suppliers (code, name, contact, phone, address, remark)
VALUES (?, ?, ?, ?, ?, ?)`

// Create 插入供应商，返回自增主键。
func (r *Repo) Create(ctx context.Context, in CreateInput) (int64, error) {
	res, err := r.db(ctx).ExecContext(ctx, insertSQL,
		in.Code, in.Name, in.Contact, in.Phone, in.Address, in.Remark,
	)
	if err != nil {
		// 1062 = 唯一索引冲突，翻译成领域错误后往上抛，
		// 这样 handler 不需要知道 MySQL 的错误码。
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return 0, ErrCodeExists
		}
		return 0, fmt.Errorf("插入供应商: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("获取新增供应商 ID: %w", err)
	}
	return id, nil
}
