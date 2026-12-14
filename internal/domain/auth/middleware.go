package auth

import (
	"errors"
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/platform/web"
)

// Middleware 负责"拦截未登录请求"并"把用户放进 context"。
type Middleware struct {
	service *Service
}

func NewMiddleware(service *Service) *Middleware {
	return &Middleware{service: service}
}

// RequireLogin 包住需要登录的 handler。
//
// 用法：mux.Handle("GET /products", authMW.RequireLogin(http.HandlerFunc(productHandler.List)))
// 这样"哪些路由需要登录"集中写在路由注册处，一眼能看清，
// 而不是散落在每个 handler 开头各写一遍 if。
func (m *Middleware) RequireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || cookie.Value == "" {
			redirectToLogin(w, r)
			return
		}

		user, err := m.service.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			// 会话失效（过期/被删/用户停用）：顺手清掉浏览器里的死 Cookie，
			// 否则用户会带着一个永远无效的 Cookie 反复被踢回登录页。
			if errors.Is(err, ErrSessionInvalid) {
				clearSessionCookie(w)
			} else {
				log.Printf("auth: 校验会话失败: %v", err)
			}
			redirectToLogin(w, r)
			return
		}

		// 权限在这里一次性查出来，随用户一起进 context：
		// 页面用 .User.Can 控制菜单，后端用 RequirePerm 拦截请求，两边同一个来源。
		perms, perr := m.service.Perms(r.Context(), user.ID)
		if perr != nil {
			// 查询失败按"无任何权限"处理：宁可少给，也不能因为一次查询失败而放行。
			log.Printf("auth: 查询用户权限失败 user=%d: %v", user.ID, perr)
			perms = map[string]bool{}
		}

		// 把当前用户写进 context，后续 handler 通过 web.UserFromContext 读取。
		// 关键在于：**用户身份来自服务端会话**，绝不从表单/URL 里的 user_id 取，
		// 否则任何人都能伪造身份。
		ctx := web.WithUser(r.Context(), &web.CurrentUser{
			ID:          user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			Perms:       perms,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequirePerm 是"功能点级"授权，必须套在 RequireLogin 之内。
//
// 为什么菜单隐藏不够：菜单只是 HTML，直接敲 URL 就绕过了。
// 真正的边界在服务端——没有这个检查，任何登录用户都能访问任意模块。
func (m *Middleware) RequirePerm(code string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := web.UserFromContext(r.Context())
			if u == nil || !u.Can(code) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>403</title>" +
					"<link rel=\"stylesheet\" href=\"/static/app.css\"></head><body class=\"auth\">" +
					"<main class=\"auth-wrap\"><h1>403 无权访问</h1>" +
					"<p class=\"sub\">当前账号没有被授予该功能（" + code + "）</p>" +
					"<p class=\"hint\">请联系账套管理员在「系统管理 → 用户与角色」中分配权限。</p>" +
					"<p><a class=\"btn btn-primary\" href=\"/products\">返回商品页</a></p>" +
					"</main></body></html>"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func redirectToLogin(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}
