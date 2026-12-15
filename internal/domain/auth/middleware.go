package auth

import (
	"errors"
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/platform/web"
)

// Middleware 负责"拦截未登录请求"并"把用户与账套连接放进 context"。
type Middleware struct {
	service *Service
}

func NewMiddleware(service *Service) *Middleware {
	return &Middleware{service: service}
}

// RequireLogin 包住需要登录的 handler。
func (m *Middleware) RequireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || cookie.Value == "" {
			redirectToLogin(w, r)
			return
		}

		// cookie 值形如 "<账套库名>.<令牌>"：先知道去哪个账套库校验，再验令牌。
		dbName, token := decodeSession(cookie.Value)
		if dbName == "" || token == "" {
			clearSessionCookie(w)
			redirectToLogin(w, r)
			return
		}

		user, db, err := m.service.Authenticate(r.Context(), dbName, token)
		if err != nil {
			if errors.Is(err, ErrSessionInvalid) {
				clearSessionCookie(w)
			} else {
				log.Printf("auth: 校验会话失败: %v", err)
			}
			redirectToLogin(w, r)
			return
		}

		// 权限在**该账套库**里查；失败按无权限处理（fail-closed）。
		perms, perr := m.service.Perms(r.Context(), dbName, db, user.ID)
		if perr != nil {
			log.Printf("auth: 查询用户权限失败 set=%s user=%d: %v", dbName, user.ID, perr)
			perms = map[string]bool{}
		}

		ctx := web.WithDB(r.Context(), db)
		ctx = web.WithUser(ctx, &web.CurrentUser{
			ID:          user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			SetDB:       dbName,
			SetName:     dbName,
			Perms:       perms,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequirePerm 是功能点级授权，必须套在 RequireLogin 之内。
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
					"<p><a class=\"btn btn-primary\" href=\"/products\">返回首页</a></p>" +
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
