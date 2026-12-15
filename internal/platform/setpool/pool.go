// Package setpool 管理"多个账套库"的连接池。
//
// 业务端进程从"启动时连死一个库"变成"按请求访问不同账套库"，
// 这里负责：按库名懒加载连接池、限制账套数量、统一关闭。
//
// 为什么用库名而不是 DSN 作为 key：账套由 account_sets.db_name 标识，
// 库名已经通过白名单校验；DSN 里含密码，不适合进入 map key 或日志。
package setpool

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/go-sql-driver/mysql"

	"github.com/Yetanxin/erp/internal/platform/store"
)

// ErrTooManySets 表示连接池里的账套数达到上限。
var ErrTooManySets = errors.New("账套数量已达上限")

// Pool 按库名缓存连接池。
type Pool struct {
	dsnTemplate string // 系统库 DSN，库名部分会被替换成目标账套库名
	maxSets     int

	mu    sync.Mutex
	conns map[string]*sql.DB
}

// New 创建账套连接池管理器。
//
// dsnTemplate 需要是一个可用的 MySQL DSN（含账号密码），
// 通常传 SYS_DSN；它的库名部分会被替换。
func New(dsnTemplate string, maxSets int) *Pool {
	return &Pool{
		dsnTemplate: dsnTemplate,
		maxSets:     maxSets,
		conns:       make(map[string]*sql.DB),
	}
}

// Get 取（必要时创建）指定账套库的连接池。
func (p *Pool) Get(ctx context.Context, dbName string) (*sql.DB, error) {
	if !ValidDBName(dbName) {
		return nil, fmt.Errorf("账套库名不合法: %q", dbName)
	}

	// 快路径：读锁即可，避免每次请求都抢写锁。
	p.mu.Lock()
	if db, ok := p.conns[dbName]; ok {
		p.mu.Unlock()
		return db, nil
	}
	if len(p.conns) >= p.maxSets {
		p.mu.Unlock()
		return nil, ErrTooManySets
	}
	p.mu.Unlock()

	dsn, err := p.dsnFor(dbName)
	if err != nil {
		return nil, err
	}
	db, err := store.Open(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("连接账套库 %s: %w", dbName, err)
	}
	// 每账套连接上限压小：总连接数 = 账套数 × 10，避免多账套把 MySQL 打满。
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)

	// 再次加锁：可能两个请求同时为同一个账套建池，后到的那个用先到的。
	p.mu.Lock()
	defer p.mu.Unlock()
	if old, ok := p.conns[dbName]; ok {
		_ = db.Close()
		return old, nil
	}
	p.conns[dbName] = db
	return db, nil
}

// Close 关闭所有连接池（进程退出时调用）。
func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for name, db := range p.conns {
		_ = db.Close()
		delete(p.conns, name)
	}
}

// dsnFor 用 mysql.ParseDSN/FormatDSN 替换库名。
// 不能做字符串替换：密码里可能含 @ / ? 等字符，替换会把 DSN 拆坏。
func (p *Pool) dsnFor(dbName string) (string, error) {
	cfg, err := mysql.ParseDSN(p.dsnTemplate)
	if err != nil {
		return "", fmt.Errorf("解析账套连接模板: %w", err)
	}
	cfg.DBName = dbName
	cfg.MultiStatements = false
	return cfg.FormatDSN(), nil
}

// ValidDBName 校验账套库名：只允许 "erp" 或以 "erp_" 开头的小写字母/数字/下划线。
func ValidDBName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	if name != "erp" && !hasPrefix(name, "erp_") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func hasPrefix(s, p string) bool {
	return len(s) >= len(p) && s[:len(p)] == p
}
