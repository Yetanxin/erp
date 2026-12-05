// Package store 存放"基础设施"：数据库连接这类与具体业务无关的东西。
//
// 它不认识任何业务表（products、purchase_orders…），只提供一个 *sql.DB 句柄。
// 业务 SQL 写在各自的 internal/<模块>/repo.go 里，这样 store 可以被所有模块复用，
// 而修改某个业务的 SQL 不会影响其他模块。
package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	// 空导入（blank import）：只执行这个包的 init() 函数，不直接使用它的导出名。
	// go-sql-driver/mysql 的 init() 里会调用 sql.Register("mysql", ...)，
	// 把驱动注册到标准库的全局驱动表里，之后 sql.Open("mysql", dsn) 才能找到它。
	// 标准库不内置 MySQL 驱动，所以这一行是必需的；写成 _ 是因为我们只用它的副作用。
	_ "github.com/go-sql-driver/mysql"
)

// Open 创建数据库连接池并验证它真的能连上。
//
// 返回的 *sql.DB 名字容易误解：它不是"一个连接"，而是**连接池的管理句柄**。
// 它内部维护着一组 TCP 连接，按需借出、用完归还。因此：
//   - 整个进程只需要一个 *sql.DB，不要每次请求都 Open 一个；
//   - 它是并发安全的，可以被多个 goroutine 同时使用；
//   - 用完要 Close()，否则连接不会释放。
func Open(ctx context.Context, dsn string) (*sql.DB, error) {
	// sql.Open 只做两件事：校验 DSN 格式、记录使用哪个驱动。
	// 它**不会真的建立 TCP 连接**，所以"这里没报错"并不代表数据库可用。
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("解析数据库配置失败: %w", err)
	}

	// ---- 连接池参数：四个数值决定服务在并发和数据库之间的行为 ----
	//
	// MaxOpenConns：同时存在的最大连接数（含空闲 + 正在用）。
	//   设为 20 意味着第 21 个并发查询会**排队等待**，而不是继续开新连接把数据库压垮。
	//   经验：MySQL 5.7 单机默认 max_connections=151，多个应用共享时要留余地；
	//   小系统 10~20 足够，太大反而会让数据库的锁竞争变严重。
	db.SetMaxOpenConns(20)
	//
	// MaxIdleConns：空闲时保留多少条连接在池里复用。
	//   如果远小于 MaxOpenConns，流量高峰过后多余的连接会被关闭，
	//   下一波高峰又要重新做 TCP 握手 + MySQL 认证（每次约几毫秒），造成"尾延迟"。
	//   这里取 10（一半），是"复用率"和"占着数据库连接不放手"之间的折中。
	db.SetMaxIdleConns(10)
	//
	// ConnMaxLifetime：一条连接从建立算起，最多活 3 分钟，到点就被关闭重建。
	//   为什么必须设？因为 MySQL 服务端也有 wait_timeout（5.7 默认 28800 秒 = 8 小时），
	//   连接被服务端单方面断开时，客户端手里的连接已经"半死"，
	//   下一个请求复用它会得到 "invalid connection" 这类偶发错误。
	//   把客户端寿命设得**明显短于**服务端超时，就能主动淘汰旧连接，避免踩这个坑。
	//   （云数据库/负载均衡后面还可能有一层 NAT 超时，通常更短，那时要调到 1 分钟级。）
	db.SetConnMaxLifetime(3 * time.Minute)
	//
	// ConnMaxIdleTime：连接空闲超过 1 分钟就关掉。
	//   与 Lifetime 的区别是它只统计"闲置时间"，用于在低峰期收缩连接数。
	db.SetConnMaxIdleTime(time.Minute)

	// PingContext 才真正建立一次连接（必要时完成 TCP + 认证 + 选库）。
	// 放在启动阶段做，是为了把"数据库连不上"这种事变成启动失败，
	// 而不是等用户点开页面时才看到 500。
	// 加超时的原因：网络不通时 TCP 默认可能要等很久，卡住启动流程。
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel() // 无论成功失败都释放这个 context 关联的定时器，避免资源泄漏

	if err := db.PingContext(pingCtx); err != nil {
		// 连接失败要自己把池关掉：sql.Open 已经创建了内部结构，不关就是泄漏。
		// 这里用 _ = 忽略关闭错误，因为真正的错误原因是 ping 失败，报它更有价值。
		_ = db.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}

	return db, nil
}
