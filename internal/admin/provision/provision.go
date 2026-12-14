// Package provision 负责"把一个账套真的建出来"：
// 建库 → 执行账套库迁移 → 初始化操作员账号与角色。
//
// 为什么单独一个包：
//   - 它需要 DSN 拼装、multiStatements 连接、embed 的 SQL 文件，
//     这些和"账套登记"（sysadmin 的 CRUD）不是一类东西；
//   - sysadmin 只需要一个接口（建/初始化/清理），不关心怎么实现。
package provision

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	erpdb "github.com/Yetanxin/erp/db"
	"github.com/Yetanxin/erp/internal/platform/migrate"
	"github.com/Yetanxin/erp/internal/platform/store"
)

// LedgerMigrationsDir 是账套库迁移在 embed.FS 里的目录。
const LedgerMigrationsDir = "migrations/set"

// Provisioner 用一个系统库 DSN 作为模板，按需生成"连到指定账套库"的 DSN。
type Provisioner struct {
	sysDSN string
}

func New(sysDSN string) *Provisioner {
	return &Provisioner{sysDSN: sysDSN}
}

// CreateSet 建库并执行账套库迁移。
//
// 注意：MySQL 的 DDL 会隐式提交，**建库/建表无法回滚**。
// 所以失败时必须显式 Drop，否则会留下一个"有表但没登记"的孤儿库。
func (p *Provisioner) CreateSet(ctx context.Context, dbName string) error {
	if err := validateDBName(dbName); err != nil {
		return err
	}

	// 1) 连系统库执行 CREATE DATABASE（需要一个已存在的库作为连接目标）
	sysConn, err := store.Open(ctx, p.sysDSN)
	if err != nil {
		return fmt.Errorf("连接系统库: %w", err)
	}
	defer sysConn.Close()

	stmt := "CREATE DATABASE IF NOT EXISTS `" + dbName + "` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci"
	if _, err := sysConn.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("创建账套库 %s: %w", dbName, err)
	}

	// 2) 连新库执行账套库迁移（multiStatements 只在这里开）
	dsn, err := p.dsnFor(dbName, true)
	if err != nil {
		return err
	}
	ledger, err := store.Open(ctx, dsn)
	if err != nil {
		return fmt.Errorf("连接新账套库 %s: %w", dbName, err)
	}
	defer ledger.Close()

	applied, err := migrate.Apply(ctx, ledger, erpdb.FS, LedgerMigrationsDir)
	if err != nil {
		return fmt.Errorf("初始化账套结构（已执行 %v）: %w", applied, err)
	}
	return nil
}

// InitOperator 在新账套里创建首个操作员，并赋予内置角色 manager（账套主管）。
//
// 为什么是"赋角色"而不是"逐条赋权限"：
//   权限只挂在角色上 = 权限来源唯一；以后调整菜单权限只改角色，
//   不用回头核对每个用户到底被单独授过什么。
func (p *Provisioner) InitOperator(ctx context.Context, dbName, username, password, roleCode string) error {
	dsn, err := p.dsnFor(dbName, false)
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, dsn)
	if err != nil {
		return fmt.Errorf("连接账套库 %s: %w", dbName, err)
	}
	defer db.Close()

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("生成密码哈希: %w", err)
	}

	res, err := db.ExecContext(ctx, `
		INSERT INTO users (username, password_hash, display_name, status)
		VALUES (?, ?, ?, 1)`, username, string(hash), "账套管理员")
	if err != nil {
		return fmt.Errorf("创建操作员: %w", err)
	}
	userID, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取操作员 ID: %w", err)
	}

	var roleID int64
	err = db.QueryRowContext(ctx, `SELECT id FROM roles WHERE code = ?`, roleCode).Scan(&roleID)
	if err != nil {
		return fmt.Errorf("查询内置角色 %s: %w", roleCode, err)
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)`, userID, roleID); err != nil {
		return fmt.Errorf("赋予角色: %w", err)
	}
	return nil
}

// Open 打开某个账套库的连接（管理端查看/维护账套内用户时使用）。
//
// 每次请求新建连接池、用完即关：管理端访问频率极低，
// 没必要像业务端那样长期持有 N 个账套的连接。
func (p *Provisioner) Open(ctx context.Context, dbName string) (*sql.DB, error) {
	if err := validateDBName(dbName); err != nil {
		return nil, err
	}
	dsn, err := p.dsnFor(dbName, false)
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, dsn)
}

// Drop 删除账套库（建库中途失败时的清理）。
func (p *Provisioner) Drop(ctx context.Context, dbName string) error {
	if err := validateDBName(dbName); err != nil {
		return err
	}
	sysConn, err := store.Open(ctx, p.sysDSN)
	if err != nil {
		return err
	}
	defer sysConn.Close()

	if _, err := sysConn.ExecContext(ctx, "DROP DATABASE IF EXISTS `"+dbName+"`"); err != nil {
		return fmt.Errorf("清理账套库 %s: %w", dbName, err)
	}
	return nil
}

// dsnFor 把系统库 DSN 的库名替换成账套库名。
//
// 用 go-sql-driver 的 ParseDSN/FormatDSN 而不是字符串替换：
// 密码里可能含 @ 或 /，用字符串替换会把 DSN 改坏（这是很常见的坑）。
func (p *Provisioner) dsnFor(dbName string, multiStatements bool) (string, error) {
	cfg, err := mysql.ParseDSN(p.sysDSN)
	if err != nil {
		return "", fmt.Errorf("解析系统库 DSN: %w", err)
	}
	if dbName != "" {
		cfg.DBName = dbName
	}
	cfg.MultiStatements = multiStatements
	return cfg.FormatDSN(), nil
}

// validateDBName 只允许 "erp_" + 小写字母/数字/下划线。
// 库名会被拼进 DDL（反引号），必须白名单校验，不能只靠反引号。
func validateDBName(name string) error {
	if !strings.HasPrefix(name, "erp_") || len(name) > 64 {
		return fmt.Errorf("账套库名不合法: %s", name)
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_'
		if !ok {
			return fmt.Errorf("账套库名只允许小写字母/数字/下划线: %s", name)
		}
	}
	return nil
}
