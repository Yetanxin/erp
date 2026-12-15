package product

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
)

// Repo 只负责"商品表怎么读写"，不做业务判断、不碰 HTTP。
// 它持有 *sql.DB（连接池句柄），每次查询都从池里借连接，用完自动归还。
type Repo struct {
	// dbOf 按请求取"当前账套"的连接：多账套后不能把连接绑死在构造时，
	// 否则选了 A 账套却读到 B 账套的数据。
	dbOf func(context.Context) *sql.DB
}

func NewRepo(dbOf func(context.Context) *sql.DB) *Repo {
	return &Repo{dbOf: dbOf}
}

func (r *Repo) db(ctx context.Context) *sql.DB { return r.dbOf(ctx) }

// listSQL 里的 ? 是占位符（MySQL 驱动会把它们替换成真正的字面量并做转义）。
//
// 永远不要用 fmt.Sprintf 拼 SQL：拼接就是 SQL 注入的入口。
// 占位符的另一个好处是 MySQL 可以缓存执行计划（服务端预处理），减少解析开销。
const listSQL = `
SELECT id, sku, name, spec, unit, category, purchase_price, sale_price, safety_stock, status
FROM products
ORDER BY id DESC
LIMIT ?`

// List 返回最近的 limit 条商品（不分状态，列表页要能看到停用商品以便排查）。
//
// 为什么把 limit 作为参数传入而不是写死在 SQL 里：
// 分页/导出等场景会复用这个方法，长度属于调用方策略，不属于 SQL 的职责。
func (r *Repo) List(ctx context.Context, limit int) ([]Product, error) {
	// QueryContext 而不是 Query：传入请求的 context，
	// 客户端断开或请求超时时，这次查询会被取消，数据库不会继续白跑。
	rows, err := r.db(ctx).QueryContext(ctx, listSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("查询商品列表: %w", err)
	}
	// rows 持有连接，必须关闭：不关就相当于从池里借了连接不还，
	// 池子满了之后所有请求都会卡死在等待连接上。
	defer rows.Close()

	// 预分配容量能减少切片扩容次数，属于微优化，但写法上也没代价。
	products := make([]Product, 0, 16)

	for rows.Next() {
		var p Product
		// Scan 的参数顺序必须与 SELECT 的列顺序**严格一致**，
		// 这也是本文件把列顺序写死在常量 SQL 里的原因之一。
		if err := rows.Scan(
			&p.ID, &p.SKU, &p.Name, &p.Spec, &p.Unit, &p.Category,
			&p.PurchasePrice, &p.SalePrice, &p.SafetyStock, &p.Status,
		); err != nil {
			return nil, fmt.Errorf("读取商品行: %w", err)
		}
		products = append(products, p)
	}

	// 关键一步，很多人会漏：rows.Next() 返回 false 有两种可能——
	// 正常读完，或中途发生错误（网络中断、结果集过大等）。
	// 只有 rows.Err() 能区分二者；漏了它，出错会被当成"数据只有这么多"。
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历商品结果集: %w", err)
	}

	return products, nil
}

// insertSQL 故意不写 status 列：让它走数据库的 DEFAULT 1（新建即启用）。
// 显式写死 1 会让"默认值的定义"同时存在于 SQL 和 DDL 两处，改一处忘另一处就是 bug。
const insertSQL = `
INSERT INTO products (sku, name, spec, unit, category, purchase_price, sale_price, safety_stock, remark)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

// Create 插入一条商品，返回自增主键。
func (r *Repo) Create(ctx context.Context, in CreateInput) (int64, error) {
	// 价格/数量以 string 传入：驱动会把它作为字符串字面量发给 MySQL，
	// 由 MySQL 精确转换成 DECIMAL。若先转成 float64，精度在客户端就已经丢了。
	res, err := r.db(ctx).ExecContext(ctx, insertSQL,
		in.SKU, in.Name, in.Spec, in.Unit, in.Category,
		in.PurchasePrice, in.SalePrice, in.SafetyStock, in.Remark,
	)
	if err != nil {
		// 把"驱动层错误"翻译成"领域错误"，是 repo 的职责。
		// 1062 = ER_DUP_ENTRY（唯一索引冲突）。errors.As 用来从包装过的
		// 错误链里取出具体的 *mysql.MySQLError。
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return 0, ErrSKUExists
		}
		// 其他错误带上原始信息返回，由上层决定是否记日志/回显。
		return 0, fmt.Errorf("插入商品: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("获取新增商品 ID: %w", err)
	}
	return id, nil
}
