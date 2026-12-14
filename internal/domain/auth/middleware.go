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

		// 把当前用户写进 context，后续 handler 通过 web.UserFromContext 读取。
		// 关键在于：**用户身份来自服务端会话**，绝不从表单/URL 里的 user_id 取，
		// 否则任何人都能伪造身份。
		ctx := web.WithUser(r.Context(), &web.CurrentUser{
			ID:          user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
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
