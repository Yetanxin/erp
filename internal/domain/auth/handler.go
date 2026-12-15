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

// lastSetCookie 记住"上次成功登录的账套"，登录页默认选中它。
// 否则默认选中排序第一个账套，很容易把 A 账套的密码输到 B 账套上。
const lastSetCookie = "erp_last_set"

type loginPage struct {
	web.Base
	Username    string // 登录失败时回填
	Error       string
	Sets        []SetOption
	SelectedSet string // 当前选中的账套库名
}

// pickDefaultSet 决定登录页默认选中哪个账套：
//  1. 上次成功登录的账套（cookie）；
//  2. 否则 DB_DSN 指向的默认账套；
//  3. 再否则就用列表里的第一个。
func (h *Handler) pickDefaultSet(r *http.Request, sets []SetOption) string {
	has := func(db string) bool {
		for _, o := range sets {
			if o.DBName == db {
				return true
			}
		}
		return false
	}
	if c, err := r.Cookie(lastSetCookie); err == nil && has(c.Value) {
		return c.Value
	}
	if def := h.service.DefaultDB(); def != "" && has(def) {
		return def
	}
	if len(sets) > 0 {
		return sets[0].DBName
	}
	return ""
}

// LoginForm 处理 GET /login。
func (h *Handler) LoginForm(w http.ResponseWriter, r *http.Request) {
	// 已经登录的人访问登录页，直接送到业务首页，避免重复登录。
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if dbName, token := decodeSession(cookie.Value); dbName != "" && token != "" {
			if _, _, err := h.service.Authenticate(r.Context(), dbName, token); err == nil {
				http.Redirect(w, r, "/products", http.StatusSeeOther)
				return
			}
		}
	}

	sets, err := h.service.Sets(r.Context())
	if err != nil {
		log.Printf("auth: 查询账套列表失败: %v", err)
	}
	h.render(w, http.StatusOK, loginPage{
		Base:        web.Base{Title: "登录"},
		Sets:        sets,
		SelectedSet: h.pickDefaultSet(r, sets),
	})
}

// Login 处理 POST /login。表单带一个 set 字段（账套库名）。
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单数据无法解析", http.StatusBadRequest)
		return
	}

	set := r.PostFormValue("set")
	username := r.PostFormValue("username")
	password := r.PostFormValue("password")

	token, dbName, user, err := h.service.Login(r.Context(), set, username, password)
	if err != nil {
		msg := "用户名或密码错误"
		switch {
		case errors.Is(err, ErrUserDisabled):
			msg = "账号已停用，请联系管理员"
		case errors.Is(err, ErrSetInvalid):
			msg = "账套不存在或已停用，请重新选择"
		case errors.Is(err, ErrInvalidCredentials):
			msg = "用户名或密码错误"
		default:
			log.Printf("auth: 登录处理失败: %v", err)
			msg = "登录失败，请稍后重试"
		}
		// 账号是按账套隔离的：改了 A 账套的密码却选 B 账套登录就会失败。
		// 直接告诉用户"你刚才选的是哪个账套"，否则这种失败完全无法自查。
		if set != "" {
			msg = msg + "（账套：" + set + "）"
		}
		sets, _ := h.service.Sets(r.Context())
		h.render(w, http.StatusUnauthorized, loginPage{
			Base:        web.Base{Title: "登录"},
			Username:    username,
			Error:       msg,
			Sets:        sets,
			SelectedSet: set,
		})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    encodeSession(dbName, token),
		Path:     "/",
		MaxAge:   int(SessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})

	// 记住这次登录成功的账套，下次打开登录页默认选它。
	http.SetCookie(w, &http.Cookie{
		Name:     lastSetCookie,
		Value:    dbName,
		Path:     "/",
		MaxAge:   30 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})

	log.Printf("auth: 用户 %s 登录账套 %s 成功", user.Username, dbName)
	http.Redirect(w, r, "/products", http.StatusSeeOther)
}

// Logout 处理 POST /logout。
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if dbName, token := decodeSession(cookie.Value); dbName != "" && token != "" {
			if err := h.service.Logout(r.Context(), dbName, token); err != nil {
				log.Printf("auth: 删除会话失败: %v", err)
			}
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
