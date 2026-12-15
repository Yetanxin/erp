package sysadmin

import (
	"errors"
	"log"
	"net/http"
	"strconv"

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

		// 侧栏"当前账套"二级入口：从 cookie 读出最近进入的账套。
		// 只影响导航显示，不参与授权；cookie 里的 id 查不到就当没有。
		var setID int64
		var setName string
		if c, err := r.Cookie(AdminSetCookie); err == nil && c.Value != "" {
			if v, perr := strconv.ParseInt(c.Value, 10, 64); perr == nil && v > 0 {
				if s, serr := m.service.repo.GetSet(r.Context(), v); serr == nil {
					setID, setName = s.ID, s.Name
				}
			}
		}

		ctx := web.WithUser(r.Context(), &web.CurrentUser{
			ID:          admin.ID,
			Username:    admin.Username,
			DisplayName: admin.DisplayName,
			SetID:       setID,
			SetName:     setName,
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
