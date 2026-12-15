package setusers

import (
	"net/http"

	"github.com/Yetanxin/erp/internal/admin/sysadmin"
	"github.com/Yetanxin/erp/internal/platform/web"
)

// withSetUser 把"当前账套"写进本次请求的用户上下文。
//
// 为什么需要它：侧栏的二级入口靠 cookie 里的"最近账套"，
// 而 cookie 是这次响应才写下的——不补这一步，用户点进账套后
// 要刷新一次才看到侧栏的「操作员与权限 / 角色与权限」。
func withSetUser(r *http.Request, set sysadmin.AccountSet) *http.Request {
	u := web.UserFromContext(r.Context())
	if u == nil {
		return r
	}
	cp := *u
	cp.SetID = set.ID
	cp.SetName = set.Name
	return r.WithContext(web.WithUser(r.Context(), &cp))
}
