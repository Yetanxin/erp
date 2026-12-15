package setusers

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/Yetanxin/erp/internal/admin/provision"
	"github.com/Yetanxin/erp/internal/admin/sysadmin"
	"github.com/Yetanxin/erp/internal/platform/web"
)

// Handler 是"账套内操作员与角色"的 HTTP 层。
type Handler struct {
	sets     *sysadmin.Repo
	prov     *provision.Provisioner
	renderer *web.Renderer
}

func NewHandler(sets *sysadmin.Repo, prov *provision.Provisioner, renderer *web.Renderer) *Handler {
	return &Handler{sets: sets, prov: prov, renderer: renderer}
}

type page struct {
	web.Base
	Set      sysadmin.AccountSet
	Users    []UserRow
	Roles    []Role
	Selected *UserRow
	Checked  map[int64]bool
	Modules  []ModuleGroup
	Notice   string
	Warn     string
}

// List 处理 GET /sets/{id}/users。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	set, db, ok := h.openSet(w, r)
	if ok {
		r = withSetUser(r, set)
	}
	if !ok {
		return
	}
	defer db.Close()

	users, err := ListUsers(r.Context(), db)
	if err != nil {
		log.Printf("setusers: 查询操作员失败 set=%s: %v", set.Code, err)
		http.Error(w, "查询失败", http.StatusInternalServerError)
		return
	}

	roles, err := ListRoles(r.Context(), db)
	if err != nil {
		log.Printf("setusers: 查询角色失败 set=%s: %v", set.Code, err)
		http.Error(w, "查询失败", http.StatusInternalServerError)
		return
	}

	// 选中用户：?user=ID，未指定时默认第一个。
	var selected *UserRow
	var selID int64
	if v := r.URL.Query().Get("user"); v != "" {
		selID, _ = strconv.ParseInt(v, 10, 64)
	}
	for i := range users {
		if users[i].ID == selID {
			selected = &users[i]
			break
		}
	}
	if selected == nil && len(users) > 0 {
		selected = &users[0]
	}

	p := page{
		Base:     web.Base{Title: "操作员与权限", User: web.UserFromContext(r.Context())},
		Set:      set,
		Users:    users,
		Roles:    roles,
		Selected: selected,
		Checked:  map[int64]bool{},
		Notice:   noticeText(r.URL.Query().Get("ok")),
		Warn:     warnText(r.URL.Query().Get("err")),
	}

	if selected != nil {
		codeSet := map[string]bool{}
		for _, c := range selected.RoleCodes {
			codeSet[c] = true
		}
		for _, ro := range roles {
			if codeSet[ro.Code] {
				p.Checked[ro.ID] = true
			}
		}
		mods, err := Modules(r.Context(), db, selected.ID)
		if err != nil {
			log.Printf("setusers: 查询权限树失败 user=%d: %v", selected.ID, err)
			http.Error(w, "查询失败", http.StatusInternalServerError)
			return
		}
		p.Modules = mods
	}

	h.render(w, http.StatusOK, "set_users.html", p)
}

// SaveRole 处理 POST /sets/{id}/users/{uid}/role（设置唯一角色）。
func (h *Handler) SaveRole(w http.ResponseWriter, r *http.Request) {
	set, db, ok := h.openSet(w, r)
	if ok {
		r = withSetUser(r, set)
	}
	if !ok {
		return
	}
	defer db.Close()

	uid, _ := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	_ = r.ParseForm()

	roleID, _ := strconv.ParseInt(r.PostFormValue("role_id"), 10, 64)

	// 防呆：把最后一个账套主管换成别的角色，这个账套就再没人能管理了。
	// 这类"把自己锁在门外"的操作必须在服务端拦住，而不是只在界面上警告。
	managerID, err := ManagerRoleID(r.Context(), db)
	if err == nil && roleID != managerID {
		if isMgr, _ := IsManager(r.Context(), db, uid); isMgr {
			if n, cerr := CountManagers(r.Context(), db); cerr == nil && n <= 1 {
				h.redirect(w, r, set.ID, uid, "err=lastmanager")
				return
			}
		}
	}

	if err := SetUserRole(r.Context(), db, uid, roleID); err != nil {
		log.Printf("setusers: 保存角色失败 user=%d: %v", uid, err)
		h.redirect(w, r, set.ID, uid, "err=save")
		return
	}
	h.redirect(w, r, set.ID, uid, "ok=role")
}

// NewUserForm 处理 GET /sets/{id}/users/new（独立的新建页）。
//
// 拆成独立页面而不是塞进列表右侧：列表页的主任务是"选人 → 看他的权限"，
// 混进一个创建表单会让两件事互相干扰。
func (h *Handler) NewUserForm(w http.ResponseWriter, r *http.Request) {
	set, db, ok := h.openSet(w, r)
	if ok {
		r = withSetUser(r, set)
	}
	if !ok {
		return
	}
	defer db.Close()

	h.render(w, http.StatusOK, "user_new.html", page{
		Base: web.Base{Title: "新建操作员", User: web.UserFromContext(r.Context())},
		Set:  set,
	})
}

// Create 处理 POST /sets/{id}/users（新建操作员）。
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	set, db, ok := h.openSet(w, r)
	if ok {
		r = withSetUser(r, set)
	}
	if !ok {
		return
	}
	defer db.Close()

	_ = r.ParseForm()
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")
	display := strings.TrimSpace(r.PostFormValue("display_name"))

	if username == "" || len(password) < 6 {
		h.redirect(w, r, set.ID, 0, "err=input")
		return
	}
	if display == "" {
		display = username
	}

	uid, err := CreateUser(r.Context(), db, username, password, display)
	if errors.Is(err, ErrUsernameExists) {
		h.redirect(w, r, set.ID, 0, "err=dup")
		return
	}
	if err != nil {
		log.Printf("setusers: 新建操作员失败 set=%s: %v", set.Code, err)
		h.redirect(w, r, set.ID, 0, "err=save")
		return
	}
	h.redirect(w, r, set.ID, uid, "ok=created")
}

// ResetPassword 处理 POST /sets/{id}/users/{uid}/password。
func (h *Handler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	set, db, ok := h.openSet(w, r)
	if ok {
		r = withSetUser(r, set)
	}
	if !ok {
		return
	}
	defer db.Close()

	uid, _ := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	_ = r.ParseForm()
	password := r.PostFormValue("password")
	if len(password) < 6 {
		h.redirect(w, r, set.ID, uid, "err=input")
		return
	}
	if err := SetPassword(r.Context(), db, uid, password); err != nil {
		log.Printf("setusers: 重置密码失败 user=%d: %v", uid, err)
		h.redirect(w, r, set.ID, uid, "err=save")
		return
	}
	h.redirect(w, r, set.ID, uid, "ok=password")
}

// openSet 按路径里的账套 ID 取账套并连上它的库。
//
// 管理端在这里"借用"账套库连接：它不参与业务事务，
// 只做低频的用户/角色维护，所以用完即关，不长持连接。
func (h *Handler) openSet(w http.ResponseWriter, r *http.Request) (sysadmin.AccountSet, *sql.DB, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return sysadmin.AccountSet{}, nil, false
	}

	set, err := h.sets.GetSet(r.Context(), id)
	if err != nil {
		if errors.Is(err, sysadmin.ErrNotFound) {
			http.NotFound(w, r)
			return sysadmin.AccountSet{}, nil, false
		}
		log.Printf("setusers: 查询账套失败 id=%d: %v", id, err)
		http.Error(w, "查询账套失败", http.StatusInternalServerError)
		return sysadmin.AccountSet{}, nil, false
	}

	db, err := h.prov.Open(r.Context(), set.DBName)
	if err != nil {
		log.Printf("setusers: 连接账套库失败 set=%s: %v", set.Code, err)
		http.Error(w, "连接账套库失败", http.StatusBadGateway)
		return sysadmin.AccountSet{}, nil, false
	}

	// 记住"最近进入的账套"，管理端侧栏据此显示该账套的二级入口。
	http.SetCookie(w, &http.Cookie{
		Name:     sysadmin.AdminSetCookie,
		Value:    strconv.FormatInt(set.ID, 10),
		Path:     "/",
		MaxAge:   7 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	return set, db, true
}

func noticeText(code string) string {
	switch code {
	case "role":
		return "角色已保存，该操作员的权限立即生效。"
	case "created":
		return "操作员已创建，请为它分配角色。"
	case "password":
		return "密码已重置。"
	}
	return ""
}

func warnText(code string) string {
	switch code {
	case "dup":
		return "操作员编码已存在。"
	case "input":
		return "输入不合法：编码不能为空，密码至少 6 位。"
	case "lastmanager":
		return "不能修改：这是当前唯一的账套主管。请先把另一个操作员设为账套主管，再调整他。"
	case "save":
		return "保存失败，请查看服务端日志。"
	}
	return ""
}

func (h *Handler) redirect(w http.ResponseWriter, r *http.Request, setID, uid int64, query string) {
	target := "/sets/" + strconv.FormatInt(setID, 10) + "/users"
	if uid > 0 {
		target += "?user=" + strconv.FormatInt(uid, 10) + "&" + query
	} else {
		target += "?" + query
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (h *Handler) render(w http.ResponseWriter, status int, pageName string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.renderer.Render(w, pageName, data); err != nil {
		log.Printf("setusers: 渲染失败: %v", err)
	}
}
