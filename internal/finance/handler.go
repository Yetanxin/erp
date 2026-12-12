package finance

import (
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/web"
)

const payableLimit = 200

// Handler 是财务模块的 HTTP 层（当前只有应付列表）。
type Handler struct {
	repo     *Repo
	renderer *web.Renderer
}

func NewHandler(repo *Repo, renderer *web.Renderer) *Handler {
	return &Handler{repo: repo, renderer: renderer}
}

type payablesPage struct {
	web.Base
	Payables []Payable
}

// ListPayables 处理 GET /payables。
func (h *Handler) ListPayables(w http.ResponseWriter, r *http.Request) {
	payables, err := h.repo.Payables(r.Context(), payableLimit)
	if err != nil {
		log.Printf("finance: 查询应付账款失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	if err := h.renderer.Render(w, "payable_list.html", payablesPage{
		Base:     web.Base{Title: "应付账款", User: web.UserFromContext(r.Context())},
		Payables: payables,
	}); err != nil {
		log.Printf("finance: 渲染应付账款页失败: %v", err)
	}
}
