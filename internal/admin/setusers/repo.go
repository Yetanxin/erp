// Package setusers 是管理端"账套内操作员与角色"的数据访问层。
//
// 它连的是**账套库**（每个账套一份用户/角色/权限），而不是系统库：
// 账号体系按账套隔离，是"一账套一库"的直接结果。
package setusers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrUsernameExists = errors.New("操作员编码已存在")
	ErrUserNotFound   = errors.New("操作员不存在")
)

// UserRow 是操作员列表的一行（角色已聚合）。
type UserRow struct {
	ID          int64
	Username    string
	DisplayName string
	Status      int
	RoleCodes   []string // 用于判断"是否角色型"与勾选
	RoleNames   string   // 展示用：账套主管 / 普通用户
}

// IsRole 与 U8 的"用户类型"列语义一致：挂了内置角色的算"角色"，否则算普通用户。
func (u UserRow) IsRole() bool {
	for _, c := range u.RoleCodes {
		if c == "manager" {
			return true
		}
	}
	return false
}

// HasRole 表示该操作员是否已分配角色。
//
// 业务上**一人一角色**（表结构允许多行，但界面与保存逻辑只写一条）：
// 多角色会让"他能看财务"的来源变成多个，审计时说不清。
func (u UserRow) HasRole() bool {
	return len(u.RoleCodes) > 0
}

// RoleCode 返回唯一角色编码（未分配时为空串）。
func (u UserRow) RoleCode() string {
	if len(u.RoleCodes) == 0 {
		return ""
	}
	return u.RoleCodes[0]
}

// TypeText 对应参考图里的"用户类型"列。
func (u UserRow) TypeText() string {
	if u.IsRole() {
		return "角色"
	}
	return "普通用户"
}

func (u UserRow) StatusText() string {
	if u.Status == 1 {
		return "启用"
	}
	return "停用"
}

func (u UserRow) StatusClass() string {
	if u.Status == 1 {
		return "on"
	}
	return "off"
}

// Role 是账套内的角色。
type Role struct {
	ID        int64
	Code      string
	Name      string
	IsBuiltin bool     // 内置角色不可删除（账套主管是兜底身份）
	Perms     []string // 该角色拥有的功能点码
}

// ModuleGroup 用于模板按"基本信息 / 供应链 / 财务"分组渲染权限树。
type ModuleGroup struct {
	Code  string
	Title string
	Items []ModuleItem
}

type ModuleItem struct {
	Code    string
	Name    string
	Checked bool
}

var moduleTitles = map[string]string{
	"basic":   "基本信息",
	"supply":  "供应链",
	"finance": "财务",
}

// ListUsers 列出操作员，并把角色聚合成一行。
func ListUsers(ctx context.Context, db *sql.DB) ([]UserRow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT u.id, u.username, u.display_name, u.status,
		       COALESCE(GROUP_CONCAT(r.code ORDER BY r.id SEPARATOR ','), '') AS role_codes,
		       COALESCE(GROUP_CONCAT(r.name ORDER BY r.id SEPARATOR ' / '), '') AS role_names
		FROM users u
		LEFT JOIN user_roles ur ON ur.user_id = u.id
		LEFT JOIN roles r ON r.id = ur.role_id
		GROUP BY u.id, u.username, u.display_name, u.status
		ORDER BY u.id`)
	if err != nil {
		return nil, fmt.Errorf("查询操作员: %w", err)
	}
	defer rows.Close()

	items := make([]UserRow, 0, 16)
	for rows.Next() {
		var u UserRow
		var codes string
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Status, &codes, &u.RoleNames); err != nil {
			return nil, fmt.Errorf("读取操作员: %w", err)
		}
		if codes != "" {
			u.RoleCodes = strings.Split(codes, ",")
		}
		items = append(items, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历操作员: %w", err)
	}
	return items, nil
}

// ListRoles 列出角色及其权限码。
func ListRoles(ctx context.Context, db *sql.DB) ([]Role, error) {
	roles := make([]Role, 0, 4)
	index := map[int64]int{}

	rows, err := db.QueryContext(ctx, `SELECT id, code, name, is_builtin FROM roles ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("查询角色: %w", err)
	}
	for rows.Next() {
		var r Role
		if err := rows.Scan(&r.ID, &r.Code, &r.Name, &r.IsBuiltin); err != nil {
			rows.Close()
			return nil, err
		}
		index[r.ID] = len(roles)
		roles = append(roles, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	prows, err := db.QueryContext(ctx, `
		SELECT rp.role_id, p.code
		FROM role_permissions rp
		JOIN permissions p ON p.id = rp.permission_id
		ORDER BY p.module, p.sort`)
	if err != nil {
		return nil, fmt.Errorf("查询角色权限: %w", err)
	}
	defer prows.Close()
	for prows.Next() {
		var roleID int64
		var code string
		if err := prows.Scan(&roleID, &code); err != nil {
			return nil, err
		}
		if i, ok := index[roleID]; ok {
			roles[i].Perms = append(roles[i].Perms, code)
		}
	}
	return roles, prows.Err()
}

// Modules 生成权限树：按模块分组，来源是该用户所属角色拥有的权限码。
//
// 只读展示（模板里 disabled）：权限只挂在角色上，
// 想改某个用户的权限就去换他的角色，而不是给他单独勾选。
func Modules(ctx context.Context, db *sql.DB, userID int64) ([]ModuleGroup, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT p.module, p.name, p.code,
		       EXISTS (
		         SELECT 1 FROM user_roles ur
		         JOIN role_permissions rp ON rp.role_id = ur.role_id
		         WHERE ur.user_id = ? AND rp.permission_id = p.id
		       ) AS owned
		FROM permissions p
		ORDER BY FIELD(p.module, 'basic', 'supply', 'finance'), p.sort`, userID)
	if err != nil {
		return nil, fmt.Errorf("查询权限树: %w", err)
	}
	defer rows.Close()

	groups := make([]ModuleGroup, 0, 3)
	pos := map[string]int{}
	for rows.Next() {
		var mod, name, code string
		var owned bool
		if err := rows.Scan(&mod, &name, &code, &owned); err != nil {
			return nil, err
		}
		i, ok := pos[mod]
		if !ok {
			title := moduleTitles[mod]
			if title == "" {
				title = mod
			}
			groups = append(groups, ModuleGroup{Code: mod, Title: title})
			i = len(groups) - 1
			pos[mod] = i
		}
		groups[i].Items = append(groups[i].Items, ModuleItem{Code: code, Name: name, Checked: owned})
	}
	return groups, rows.Err()
}

// SetUserRole 设置某用户的**唯一**角色（roleID=0 表示不分配）。
//
// 先删后插保证"一人一角色"这条业务约束：即使历史上残留了多行，保存一次也会收敛成一行。
func SetUserRole(ctx context.Context, db *sql.DB, userID, roleID int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启事务: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM user_roles WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("清除原角色: %w", err)
	}
	if roleID > 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)`, userID, roleID); err != nil {
			return fmt.Errorf("写入角色: %w", err)
		}
	}
	return tx.Commit()
}

// CreateUser 新建操作员（默认启用）。
func CreateUser(ctx context.Context, db *sql.DB, username, password, displayName string) (int64, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, fmt.Errorf("生成密码哈希: %w", err)
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO users (username, password_hash, display_name, status)
		VALUES (?, ?, ?, 1)`, username, string(hash), displayName)
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return 0, ErrUsernameExists
		}
		return 0, fmt.Errorf("创建操作员: %w", err)
	}
	return res.LastInsertId()
}

// SetPassword 重置密码，并让该用户的所有现有会话立即失效。
//
// 两件事必须在同一个事务里：只改哈希不删会话的话，
// 管理员"改了密码"之后，对方手里的旧 Cookie 仍能继续用 12 小时。
func SetPassword(ctx context.Context, db *sql.DB, userID int64, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("生成密码哈希: %w", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启事务: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("清除旧会话: %w", err)
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ? WHERE id = ?`, string(hash), userID)
	if err != nil {
		return fmt.Errorf("重置密码: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return tx.Commit()
}
