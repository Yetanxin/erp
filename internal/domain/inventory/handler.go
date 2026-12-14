package inventory

import (
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/platform/web"
)

const (
	balanceLimit  = 200 // 余额一次最多展示的商品数
	movementLimit = 50  // 流水一次最多展示的条数
)

// Handler 是库存模块的 HTTP 层（当前只有查询）。
type Handler struct {
	repo     *Repo
	renderer *web.Renderer
}

func NewHandler(repo *Repo, renderer *web.Renderer) *Handler {
	return &Handler{repo: repo, renderer: renderer}
}

type pageData struct {
	web.Base
	Balances  []Balance
	Movements []Movement
}

// List 处理 GET /inventory：一次请求同时渲染"余额"和"流水"两块。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	balances, err := h.repo.Balances(r.Context(), balanceLimit)
	if err != nil {
		log.Printf("inventory: 查询库存余额失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	movements, err := h.repo.Movements(r.Context(), movementLimit)
	if err != nil {
		log.Printf("inventory: 查询库存流水失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	if err := h.renderer.Render(w, "inventory_list.html", pageData{
		Base:      web.Base{Title: "库存查询", User: web.UserFromContext(r.Context())},
		Balances:  balances,
		Movements: movements,
	}); err != nil {
		log.Printf("inventory: 渲染库存页失败: %v", err)
	}
}
