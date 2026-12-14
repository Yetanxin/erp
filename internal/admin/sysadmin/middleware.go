package sysadmin

import (
	"errors"
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/platform/web"
)

// Middleware 拦截未登录的管理端请求，并把当前管理员放进 context。
type Middleware struct {
	service *Service
}

func NewMiddleware(service *Service) *Middleware {
	return &Middleware{service: service}
}

// RequireAdmin 包住需要登录的管理端 handler。
func (m *Middleware) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || cookie.Value == "" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		admin, err := m.service.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			if errors.Is(err, ErrSessionInvalid) {
				clearSessionCookie(w)
			} else {
				log.Printf("sysadmin: 校验会话失败: %v", err)
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		ctx := web.WithUser(r.Context(), &web.CurrentUser{
			ID:          admin.ID,
			Username:    admin.Username,
			DisplayName: admin.DisplayName,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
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
