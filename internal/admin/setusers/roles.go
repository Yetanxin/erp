package setusers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

var (
	ErrRoleCodeExists = errors.New("角色编码已存在")
	ErrRoleNotFound   = errors.New("角色不存在")
)

// 角色编码规则：小写字母开头，允许小写字母/数字/下划线。
var reRoleCode = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

// PermRow 是一个功能点（权限码）。
type PermRow struct {
	ID   int64
	Code string
	Name string
}

// PermGroup 是按模块分组后的权限清单，用于渲染可勾选的权限树。
type PermGroup struct {
	Code  string
	Title string
	Items []PermRow
}

// ListPermissions 返回全部功能点（按模块 + 排序）。
func ListPermissions(ctx context.Context, db *sql.DB) ([]PermGroup, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, module, name, code
		FROM permissions
		ORDER BY FIELD(module, 'basic', 'supply', 'finance'), sort`)
	if err != nil {
		return nil, fmt.Errorf("查询功能点: %w", err)
	}
	defer rows.Close()

	groups := make([]PermGroup, 0, 3)
	pos := map[string]int{}
	for rows.Next() {
		var mod string
		var p PermRow
		if err := rows.Scan(&p.ID, &mod, &p.Name, &p.Code); err != nil {
			return nil, err
		}
		i, ok := pos[mod]
		if !ok {
			title := moduleTitles[mod]
			if title == "" {
				title = mod
			}
			groups = append(groups, PermGroup{Code: mod, Title: title})
			i = len(groups) - 1
			pos[mod] = i
		}
		groups[i].Items = append(groups[i].Items, p)
	}
	return groups, rows.Err()
}

// RolePermIDs 返回"角色 → 已勾选的功能点 ID"，用于渲染勾选状态。
func RolePermIDs(ctx context.Context, db *sql.DB) (map[int64][]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT role_id, permission_id FROM role_permissions`)
	if err != nil {
		return nil, fmt.Errorf("查询角色权限: %w", err)
	}
	defer rows.Close()

	m := map[int64][]int64{}
	for rows.Next() {
		var rid, pid int64
		if err := rows.Scan(&rid, &pid); err != nil {
			return nil, err
		}
		m[rid] = append(m[rid], pid)
	}
	return m, rows.Err()
}

// CreateRole 新建角色（默认启用，非内置）。
func CreateRole(ctx context.Context, db *sql.DB, code, name string) (int64, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	name = strings.TrimSpace(name)

	if !reRoleCode.MatchString(code) {
		return 0, fmt.Errorf("角色编码需为小写字母开头、2~32 位小写字母/数字/下划线")
	}
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return 0, fmt.Errorf("角色名称不能为空且最多 64 个字符")
	}

	res, err := db.ExecContext(ctx, `
		INSERT INTO roles (code, name, is_builtin, status) VALUES (?, ?, 0, 1)`, code, name)
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return 0, ErrRoleCodeExists
		}
		return 0, fmt.Errorf("创建角色: %w", err)
	}
	return res.LastInsertId()
}

// SetRolePerms 整体替换角色的功能点（先删后插，单事务）。
func SetRolePerms(ctx context.Context, db *sql.DB, roleID int64, permIDs []int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启事务: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM roles WHERE id = ?`, roleID).Scan(&exists); err != nil {
		return fmt.Errorf("校验角色: %w", err)
	}
	if exists == 0 {
		return ErrRoleNotFound
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = ?`, roleID); err != nil {
		return fmt.Errorf("清除原权限: %w", err)
	}
	for _, pid := range permIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, roleID, pid); err != nil {
			return fmt.Errorf("写入权限: %w", err)
		}
	}
	return tx.Commit()
}

// IsManager 判断该用户当前是否是账套主管。
func IsManager(ctx context.Context, db *sql.DB, userID int64) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = ? AND r.code = 'manager'`, userID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("判断账套主管: %w", err)
	}
	return n > 0, nil
}

// ManagerRoleID 返回内置角色 manager 的 ID。
func ManagerRoleID(ctx context.Context, db *sql.DB) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT id FROM roles WHERE code = 'manager'`).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("查询账套主管角色: %w", err)
	}
	return id, nil
}

// CountManagers 统计拥有 manager 角色的启用用户数。
// 用于在"把账套主管权限清空"之前给出警告：清空后这个账套就没人能管了。
func CountManagers(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT u.id)
		FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles r ON r.id = ur.role_id
		WHERE r.code = 'manager' AND u.status = 1`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("统计账套主管: %w", err)
	}
	return n, nil
}
