package auth

import (
	"errors"
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/platform/web"
)

// Handler 处理登录页与登录/登出请求。
type Handler struct {
	service  *Service
	renderer *web.Renderer
}

func NewHandler(service *Service, renderer *web.Renderer) *Handler {
	return &Handler{service: service, renderer: renderer}
}

type loginPage struct {
	web.Base
	Username string // 登录失败时回填，省得用户重输
	Error    string
}

// LoginForm 处理 GET /login。
func (h *Handler) LoginForm(w http.ResponseWriter, r *http.Request) {
	// 已经登录的人访问登录页，直接送到业务首页，避免重复登录。
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if _, err := h.service.Authenticate(r.Context(), cookie.Value); err == nil {
			http.Redirect(w, r, "/products", http.StatusSeeOther)
			return
		}
	}
	h.render(w, http.StatusOK, loginPage{Base: web.Base{Title: "登录"}})
}

// Login 处理 POST /login。
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单数据无法解析", http.StatusBadRequest)
		return
	}

	username := r.PostFormValue("username")
	password := r.PostFormValue("password")

	token, user, err := h.service.Login(r.Context(), username, password)
	if err != nil {
		// 对外只暴露粗粒度原因；细节（是用户不存在还是数据库出错）只进日志。
		msg := "用户名或密码错误"
		switch {
		case errors.Is(err, ErrUserDisabled):
			msg = "账号已停用，请联系管理员"
		case errors.Is(err, ErrInvalidCredentials):
			msg = "用户名或密码错误"
		default:
			log.Printf("auth: 登录处理失败: %v", err)
			msg = "登录失败，请稍后重试"
		}
		h.render(w, http.StatusUnauthorized, loginPage{
			Base:     web.Base{Title: "登录"},
			Username: username,
			Error:    msg,
		})
		return
	}

	// HttpOnly：JS 读不到这个 Cookie，降低 XSS 窃取会话的风险。
	// SameSite=Lax：跨站请求默认不带 Cookie，缓解 CSRF；
	// 本项目的状态变更都用 POST，配合 Lax 已经能挡掉大部分跨站伪造。
	// Secure：仅 HTTPS 时下发；本地 http 调试时为 false（r.TLS == nil）。
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(SessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})

	log.Printf("auth: 用户 %s 登录成功", user.Username)
	http.Redirect(w, r, "/products", http.StatusSeeOther)
}

// Logout 处理 POST /logout。
//
// 用 POST 而不是 GET：登出会改变状态（删除会话），
// 做成链接的话，别人在页面里嵌一张 <img src="/logout"> 就能把你踢下线。
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if err := h.service.Logout(r.Context(), cookie.Value); err != nil {
			log.Printf("auth: 删除会话失败: %v", err)
		}
	}
	clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (h *Handler) render(w http.ResponseWriter, status int, data loginPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.renderer.Render(w, "login.html", data); err != nil {
		log.Printf("auth: 渲染登录页失败: %v", err)
	}
}
