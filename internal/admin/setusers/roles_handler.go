package setusers

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/Yetanxin/erp/internal/admin/sysadmin"
	"github.com/Yetanxin/erp/internal/platform/web"
)

type rolesPage struct {
	web.Base
	Set      sysadmin.AccountSet
	Roles    []Role
	Selected *Role
	Groups   []PermGroup
	Checked  map[int64]bool
	Notice   string
	Warn     string
}

// Roles 处理 GET /sets/{id}/roles（角色列表 + 权限编辑）。
func (h *Handler) Roles(w http.ResponseWriter, r *http.Request) {
	set, db, ok := h.openSet(w, r)
	if ok {
		r = withSetUser(r, set)
	}
	if !ok {
		return
	}
	defer db.Close()

	roles, err := ListRoles(r.Context(), db)
	if err != nil {
		log.Printf("setusers: 查询角色失败 set=%s: %v", set.Code, err)
		http.Error(w, "查询失败", http.StatusInternalServerError)
		return
	}
	groups, err := ListPermissions(r.Context(), db)
	if err != nil {
		log.Printf("setusers: 查询功能点失败 set=%s: %v", set.Code, err)
		http.Error(w, "查询失败", http.StatusInternalServerError)
		return
	}
	rolePerms, err := RolePermIDs(r.Context(), db)
	if err != nil {
		log.Printf("setusers: 查询角色权限失败 set=%s: %v", set.Code, err)
		http.Error(w, "查询失败", http.StatusInternalServerError)
		return
	}

	var selected *Role
	if v := r.URL.Query().Get("role"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			for i := range roles {
				if roles[i].ID == id {
					selected = &roles[i]
					break
				}
			}
		}
	}
	if selected == nil && len(roles) > 0 {
		selected = &roles[0]
	}

	checked := map[int64]bool{}
	if selected != nil {
		for _, pid := range rolePerms[selected.ID] {
			checked[pid] = true
		}
	}

	h.render(w, http.StatusOK, "role_list.html", rolesPage{
		Base:     web.Base{Title: "角色与权限", User: web.UserFromContext(r.Context())},
		Set:      set,
		Roles:    roles,
		Selected: selected,
		Groups:   groups,
		Checked:  checked,
		Notice:   roleNoticeText(r.URL.Query().Get("ok")),
		Warn:     roleWarnText(r.URL.Query().Get("err")),
	})
}

// CreateRole 处理 POST /sets/{id}/roles。
func (h *Handler) CreateRole(w http.ResponseWriter, r *http.Request) {
	set, db, ok := h.openSet(w, r)
	if ok {
		r = withSetUser(r, set)
	}
	if !ok {
		return
	}
	defer db.Close()

	_ = r.ParseForm()
	rid, err := CreateRole(r.Context(), db, r.PostFormValue("code"), r.PostFormValue("name"))
	if errors.Is(err, ErrRoleCodeExists) {
		http.Redirect(w, r, "/sets/"+strconv.FormatInt(set.ID, 10)+"/roles?err=dup", http.StatusSeeOther)
		return
	}
	if err != nil {
		log.Printf("setusers: 创建角色失败 set=%s: %v", set.Code, err)
		http.Redirect(w, r, "/sets/"+strconv.FormatInt(set.ID, 10)+"/roles?err=input", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r,
		"/sets/"+strconv.FormatInt(set.ID, 10)+"/roles?role="+strconv.FormatInt(rid, 10)+"&ok=created",
		http.StatusSeeOther)
}

// SaveRolePerms 处理 POST /sets/{id}/roles/{rid}/perms。
func (h *Handler) SaveRolePerms(w http.ResponseWriter, r *http.Request) {
	set, db, ok := h.openSet(w, r)
	if ok {
		r = withSetUser(r, set)
	}
	if !ok {
		return
	}
	defer db.Close()

	rid, _ := strconv.ParseInt(r.PathValue("rid"), 10, 64)
	_ = r.ParseForm()

	ids := make([]int64, 0, 8)
	for _, raw := range r.PostForm["permission_ids"] {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}

	base := "/sets/" + strconv.FormatInt(set.ID, 10) + "/roles?role=" + strconv.FormatInt(rid, 10)

	if err := SetRolePerms(r.Context(), db, rid, ids); err != nil {
		log.Printf("setusers: 保存角色权限失败 role=%d: %v", rid, err)
		http.Redirect(w, r, base+"&err=save", http.StatusSeeOther)
		return
	}

	// 清空账套主管的权限会让这个账套没人能管理，给出提示（不阻止，管理员可能正在重构角色）。
	if len(ids) == 0 {
		if n, err := CountManagers(r.Context(), db); err == nil && n > 0 {
			http.Redirect(w, r, base+"&ok=saved-empty", http.StatusSeeOther)
			return
		}
	}
	http.Redirect(w, r, base+"&ok=saved", http.StatusSeeOther)
}

func roleNoticeText(code string) string {
	switch code {
	case "created":
		return "角色已创建，请为它勾选权限。"
	case "saved":
		return "角色权限已保存，属于该角色的操作员立即生效。"
	case "saved-empty":
		return "已保存，但该角色当前没有任何权限——属于它的操作员将无法访问任何模块。"
	}
	return ""
}

func roleWarnText(code string) string {
	switch code {
	case "dup":
		return "角色编码已存在。"
	case "input":
		return "输入不合法：编码需小写字母开头（2~32 位），名称不能为空。"
	case "save":
		return "保存失败，请查看服务端日志。"
	}
	return ""
}
