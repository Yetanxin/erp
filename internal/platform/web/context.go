package web

import (
	"context"
	"database/sql"
)

// CurrentUser 是"当前登录用户"在页面层的轻量表示。
//
// 为什么不直接用 auth 包的 User 结构体？
// 因为 web 是底层公共包，如果它 import auth，而 auth 的 handler 又要 import web
// 渲染模板，就形成了循环依赖。这里定义一个与业务无关的最小结构，
// 由认证中间件负责填充（转换），web 包对它一无所知。
type CurrentUser struct {
	ID          int64
	Username    string
	DisplayName string

	// SetDB / SetName 是本次会话所在的账套（一账套一库，SetDB 即库名）。
	SetDB   string
	SetName string
	// SetID 是管理端"当前在管理哪个账套"（来自 cookie，用于侧栏二级导航）。
	SetID int64

	// Perms 是该用户拥有的功能点码集合（来自"用户→角色→功能点"）。
	// 放在 CurrentUser 上而不是 Base 上，是因为 handler 已经习惯写
	// User: web.UserFromContext(r.Context())，这样模板直接 .User.Can 即可，
	// 不必去改十几个页面的数据结构。
	Perms map[string]bool
}

// Can 判断是否拥有某个功能点。接收者为 nil 时返回 false（未登录页面安全）。
func (u *CurrentUser) Can(code string) bool {
	if u == nil {
		return false
	}
	return u.Perms[code]
}

// userKey 是 context 的私有 key 类型。
// 用自定义空结构体而不是字符串，可以避免与其他包写入同名 key 冲突。
type userKey struct{}

// WithUser 把当前用户放入 context，供后续 handler 读取。
func WithUser(ctx context.Context, u *CurrentUser) context.Context {
	return context.WithValue(ctx, userKey{}, u)
}

// UserFromContext 读取当前用户；未登录时返回 nil。
// handler 里应把它作为一个"可能为 nil"的值使用（未登录时中间件已经拦掉了，
// 但直接调用 handler 的测试代码可能没有用户）。
func UserFromContext(ctx context.Context) *CurrentUser {
	u, _ := ctx.Value(userKey{}).(*CurrentUser)
	return u
}

// Base 是所有页面数据结构的公共部分，被各模块的 page 结构体**嵌入**使用。
//
// 嵌入（embedding）的好处：模板里依然可以用 {{.Title}}、{{.User}}，
// 不需要改成 {{.Base.Title}} 那种别扭写法，也不用重写所有模板。
type Base struct {
	Title string
	User  *CurrentUser
}

// dbKey 是"当前请求应使用的账套库连接"在 context 里的 key。
type dbKey struct{}

// WithDB 把请求级账套连接放进 context。
// 多账套后，业务代码不能再依赖启动时连死的那个 *sql.DB，
// 而是每个请求按会话里的账套取库 —— 这个值就是传递通道。
func WithDB(ctx context.Context, db *sql.DB) context.Context {
	return context.WithValue(ctx, dbKey{}, db)
}

// DBFromContext 取当前请求的账套连接。
func DBFromContext(ctx context.Context) *sql.DB {
	db, _ := ctx.Value(dbKey{}).(*sql.DB)
	return db
}
