package sysadmin

import (
	"errors"
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/platform/form"
	"github.com/Yetanxin/erp/internal/platform/web"
)

const setLimit = 200

// Handler 是系统管理端的 HTTP 层。
type Handler struct {
	service  *Service
	renderer *web.Renderer
}

func NewHandler(service *Service, renderer *web.Renderer) *Handler {
	return &Handler{service: service, renderer: renderer}
}

type loginPage struct {
	web.Base
	Username string
	Error    string
}

type setsPage struct {
	web.Base
	Sets []AccountSet
}

type setFormPage struct {
	web.Base
	In     CreateSetInput
	Errors *form.FieldError
}

// LoginForm 处理 GET /login。
func (h *Handler) LoginForm(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if _, err := h.service.Authenticate(r.Context(), cookie.Value); err == nil {
			http.Redirect(w, r, "/sets", http.StatusSeeOther)
			return
		}
	}
	h.render(w, http.StatusOK, "login.html", loginPage{Base: web.Base{Title: "系统管理登录"}})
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

	token, admin, err := h.service.Login(r.Context(), username, password)
	if err != nil {
		msg := "用户名或密码错误"
		switch {
		case errors.Is(err, ErrAdminDisabled):
			msg = "账号已停用"
		case errors.Is(err, ErrInvalidCredentials):
			msg = "用户名或密码错误"
		default:
			log.Printf("sysadmin: 登录处理失败: %v", err)
			msg = "登录失败，请稍后重试"
		}
		h.render(w, http.StatusUnauthorized, "login.html", loginPage{
			Base:     web.Base{Title: "系统管理登录"},
			Username: username,
			Error:    msg,
		})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(SessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})

	log.Printf("sysadmin: 管理员 %s 登录成功", admin.Username)
	http.Redirect(w, r, "/sets", http.StatusSeeOther)
}

// Logout 处理 POST /logout。
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if err := h.service.Logout(r.Context(), cookie.Value); err != nil {
			log.Printf("sysadmin: 删除会话失败: %v", err)
		}
	}
	clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ListSets 处理 GET /sets。
func (h *Handler) ListSets(w http.ResponseWriter, r *http.Request) {
	sets, err := h.service.ListSets(r.Context(), setLimit)
	if err != nil {
		log.Printf("sysadmin: 查询账套失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}
	h.render(w, http.StatusOK, "set_list.html", setsPage{
		Base: web.Base{Title: "账套管理", User: web.UserFromContext(r.Context())},
		Sets: sets,
	})
}

// NewSetForm 处理 GET /sets/new。
func (h *Handler) NewSetForm(w http.ResponseWriter, r *http.Request) {
	h.renderForm(w, http.StatusOK, setFormPage{
		Base: web.Base{Title: "新建账套", User: web.UserFromContext(r.Context())},
	})
}

// CreateSet 处理 POST /sets。
func (h *Handler) CreateSet(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单数据无法解析", http.StatusBadRequest)
		return
	}

	in := CreateSetInput{
		Code:   r.PostFormValue("code"),
		Name:   r.PostFormValue("name"),
		DBName: r.PostFormValue("db_name"),
		Remark: r.PostFormValue("remark"),
	}

	id, err := h.service.CreateSet(r.Context(), in)
	if err == nil {
		log.Printf("sysadmin: 账套登记成功 id=%d code=%s", id, in.Code)
		http.Redirect(w, r, "/sets", http.StatusSeeOther)
		return
	}

	var fieldErr *form.FieldError
	switch {
	case errors.As(err, &fieldErr):
		h.renderForm(w, http.StatusBadRequest, setFormPage{
			Base:   web.Base{Title: "新建账套", User: web.UserFromContext(r.Context())},
			In:     in,
			Errors: fieldErr,
		})
	case errors.Is(err, ErrCodeExists):
		dup := form.New()
		dup.Add("code", "该账套编码或库名已存在")
		h.renderForm(w, http.StatusConflict, setFormPage{
			Base:   web.Base{Title: "新建账套", User: web.UserFromContext(r.Context())},
			In:     in,
			Errors: dup,
		})
	case errors.Is(err, ErrProvisionFailed):
		// 具体原因可能是建库失败/迁移失败/赋角色失败，只写日志：
		// 里面会带库名与 MySQL 错误，不适合直接回显给使用者。
		log.Printf("sysadmin: 账套初始化失败 code=%s: %v", in.Code, err)
		provErr := form.New()
		provErr.Add("code", "账套创建失败（建库或初始化出错），请查看服务端日志")
		h.renderForm(w, http.StatusInternalServerError, setFormPage{
			Base:   web.Base{Title: "新建账套", User: web.UserFromContext(r.Context())},
			In:     in,
			Errors: provErr,
		})
	default:
		log.Printf("sysadmin: 创建账套失败: %v", err)
		http.Error(w, "创建失败，请稍后重试", http.StatusInternalServerError)
	}
}

func (h *Handler) render(w http.ResponseWriter, status int, page string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.renderer.Render(w, page, data); err != nil {
		log.Printf("sysadmin: 渲染 %s 失败: %v", page, err)
	}
}

func (h *Handler) renderForm(w http.ResponseWriter, status int, data setFormPage) {
	h.render(w, status, "set_new.html", data)
}
