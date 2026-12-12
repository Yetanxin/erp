// Package auth 负责"认证"：谁能登录、当前请求是谁。
//
// 范围说明：本轮只做认证（登录/登出/会话），**授权（角色权限）在下一步**。
// 两者分开是因为它们的失败语义不同：
//   未登录 → 302 跳登录页；
//   已登录但无权限 → 403。
// 混在一起会导致"权限不足也跳登录页"这种让人困惑的行为。
package auth

import (
	"errors"
	"time"
)

// SessionTTL 是会话有效期。
// 12 小时：覆盖一个工作日，第二天早上需要重新登录，是"安全"与"便利"的常见折中。
const SessionTTL = 12 * time.Hour

// SessionCookieName 是存放会话令牌的 Cookie 名。
const SessionCookieName = "erp_session"

var (
	// ErrInvalidCredentials 故意不区分"用户不存在"和"密码错误"。
	// 如果分开提示，攻击者可以借此枚举出系统里有哪些用户名。
	ErrInvalidCredentials = errors.New("用户名或密码错误")
	ErrUserDisabled       = errors.New("账号已停用")
	ErrUserNotFound       = errors.New("用户不存在")
	ErrSessionInvalid     = errors.New("会话无效或已过期")
)

// User 是认证层面的用户信息（不含密码哈希）。
type User struct {
	ID          int64
	Username    string
	DisplayName string
	Status      int
}

// Enabled 表示账号可用。
func (u User) Enabled() bool {
	return u.Status == 1
}
