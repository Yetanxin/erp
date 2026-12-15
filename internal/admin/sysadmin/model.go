// Package sysadmin 是【系统管理端】的业务域：管理员登录、账套登记。
//
// 它和业务域（product/purchase/finance…）刻意分开：
//   - 连的是系统库 erp_sys，而业务域连的是某个账套库；
//   - 身份是"系统管理员"，权限是"建账套/管账套"，不含任何业务单据权限。
//
// 为什么不做成业务模块里的一个页面：
//   管理面的生命周期和业务面不同（建账套、改配置不该要求停业务），
//   而且账号体系物理隔离，能避免"系统管理员顺手看客户单据"这类越权。
package sysadmin

import (
	"errors"
	"time"
)

const (
	// SessionCookieName 与业务端的 cookie 名不同：
	// 两个服务端口不同、路径不同，但同域下同名 cookie 会互相覆盖。
	SessionCookieName = "erp_sys_session"

	// AdminSetCookie 记住"管理员最近进入的是哪个账套"，
	// 用于侧栏显示该账套的二级入口（操作员 / 角色）。
	// 它只影响导航显示，不参与任何权限判断。
	AdminSetCookie = "erp_admin_set"

	// SessionTTL 管理端会话更短：它的操作（建账套）影响面更大。
	SessionTTL = 8 * time.Hour
)

var (
	ErrInvalidCredentials = errors.New("用户名或密码错误")
	ErrAdminDisabled      = errors.New("账号已停用")
	ErrAdminNotFound      = errors.New("管理员不存在")
	ErrSessionInvalid     = errors.New("会话无效或已过期")

	ErrCodeExists = errors.New("账套编码或库名已存在")
	ErrNotFound   = errors.New("账套不存在")

	// ErrProvisionFailed 表示"建库/初始化/赋角色"失败。
	// 对外只给一句笼统提示，具体原因写日志（可能含库名、SQL 错误）。
	ErrProvisionFailed = errors.New("账套初始化失败")
)

// 新账套自动创建的首个操作员。
//
// 为什么要自动建：一账套一库，新库是空的，没有账号就连业务端都登不进去。
// 密码是固定演示值，交付时必须要求修改（README 有说明）。
const (
	DefaultOperatorUsername = "admin"
	DefaultOperatorPassword = "admin123"
	DefaultOperatorRole     = "manager" // 内置角色：账套主管（0009 迁移里预置）
)

// Admin 是管理端登录身份（不含密码哈希）。
type Admin struct {
	ID          int64
	Username    string
	DisplayName string
	Status      int
}

func (a Admin) Enabled() bool { return a.Status == 1 }

// AccountSet 是账套登记信息。
//
// 注意：这里只登记"账套叫什么、库叫什么"；建库与初始化表是下一步的动作，
// 所以状态只有启用/停用，不代表"库已就绪"。
type AccountSet struct {
	ID        int64
	Code      string
	Name      string
	DBName    string
	Remark    string
	Status    int
	CreatedAt time.Time
}

func (s AccountSet) StatusText() string {
	if s.Status == 1 {
		return "启用"
	}
	return "停用"
}

func (s AccountSet) StatusClass() string {
	if s.Status == 1 {
		return "on"
	}
	return "off"
}

// CreateSetInput 是新建账套的原始表单输入。
type CreateSetInput struct {
	Code   string
	Name   string
	DBName string
	Remark string
}

// CreateSetParams 是校验/归一化之后的数据。
type CreateSetParams struct {
	Code   string
	Name   string
	DBName string
	Remark string
}
