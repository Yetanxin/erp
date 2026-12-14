package supplier

import (
	"errors"
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/platform/form"
	"github.com/Yetanxin/erp/internal/platform/web"
)

const listLimit = 200

// Handler 是供应商模块的 HTTP 层。
type Handler struct {
	service  *Service
	renderer *web.Renderer
}

func NewHandler(service *Service, renderer *web.Renderer) *Handler {
	return &Handler{service: service, renderer: renderer}
}

type listPage struct {
	web.Base
	Suppliers []Supplier
}

type formPage struct {
	web.Base
	In     CreateInput
	Errors *form.FieldError
}

// List 处理 GET /suppliers。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	suppliers, err := h.service.List(r.Context(), listLimit)
	if err != nil {
		log.Printf("supplier: 查询供应商列表失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	if err := h.renderer.Render(w, "supplier_list.html", listPage{
		Base:      web.Base{Title: "供应商列表", User: web.UserFromContext(r.Context())},
		Suppliers: suppliers,
	}); err != nil {
		log.Printf("supplier: 渲染供应商列表页失败: %v", err)
	}
}

// NewForm 处理 GET /suppliers/new。
func (h *Handler) NewForm(w http.ResponseWriter, r *http.Request) {
	h.renderForm(w, r, http.StatusOK, formPage{Base: web.Base{Title: "新增供应商", User: web.UserFromContext(r.Context())}})
}

// Create 处理 POST /suppliers，成功走 PRG（303 跳回列表，避免 F5 重复提交）。
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单数据无法解析", http.StatusBadRequest)
		return
	}

	in := CreateInput{
		Code:    r.PostFormValue("code"),
		Name:    r.PostFormValue("name"),
		Contact: r.PostFormValue("contact"),
		Phone:   r.PostFormValue("phone"),
		Address: r.PostFormValue("address"),
		Remark:  r.PostFormValue("remark"),
	}

	id, err := h.service.Create(r.Context(), in)
	if err == nil {
		log.Printf("supplier: 新增供应商成功 id=%d code=%s", id, in.Code)
		http.Redirect(w, r, "/suppliers", http.StatusSeeOther)
		return
	}

	var fieldErr *form.FieldError
	switch {
	case errors.As(err, &fieldErr):
		h.renderForm(w, r, http.StatusBadRequest, formPage{
			Base:   web.Base{Title: "新增供应商", User: web.UserFromContext(r.Context())},
			In:     in,
			Errors: fieldErr,
		})

	case errors.Is(err, ErrCodeExists):
		dupErr := form.New()
		dupErr.Add("code", "该供应商编码已存在，请换一个")
		h.renderForm(w, r, http.StatusConflict, formPage{
			Base:   web.Base{Title: "新增供应商", User: web.UserFromContext(r.Context())},
			In:     in,
			Errors: dupErr,
		})

	default:
		log.Printf("supplier: 新增供应商失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
	}
}

func (h *Handler) renderForm(w http.ResponseWriter, r *http.Request, status int, data formPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.renderer.Render(w, "supplier_new.html", data); err != nil {
		log.Printf("supplier: 渲染新增供应商页失败: %v", err)
	}
}
