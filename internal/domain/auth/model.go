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
	"strings"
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
	ErrSetInvalid         = errors.New("账套不存在或已停用")
)

// SetOption 是登录页下拉里的账套。
type SetOption struct {
	DBName string // 账套库名，如 erp / erp_setdemo
	Name   string // 账套名称，如 默认账套
}

// 会话 cookie 的值格式：<账套库名>.<令牌>
//
// 为什么把账套库名带在 cookie 里（而不是存进会话表）：
//   会话表在各自账套库里，用 token 反查时不知道去哪个库查——
//   库名带在 cookie 前面，就变成"先知道去哪查，再验证 token"。
// 安全性：库名是客户端可控的，但它只决定"去哪个账套库校验 token"，
//   拿不到该账套的合法 token 一样过不了校验（token 是 32 字节随机值）。
const sessionSeparator = "."

func encodeSession(dbName, token string) string {
	return dbName + sessionSeparator + token
}

// decodeSession 解析 cookie 值；格式不对时返回空串。
func decodeSession(raw string) (dbName, token string) {
	dbName, token, ok := strings.Cut(raw, sessionSeparator)
	if !ok {
		return "", ""
	}
	return dbName, token
}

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
