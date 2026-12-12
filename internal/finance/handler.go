package finance

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/Yetanxin/erp/internal/form"
	"github.com/Yetanxin/erp/internal/web"
)

const (
	payableLimit  = 200
	paymentLimit  = 200
	supplierLimit = 500
)

// Handler 是财务模块的 HTTP 层（应付列表、付款列表、登记付款）。
type Handler struct {
	service  *Service
	renderer *web.Renderer
}

func NewHandler(service *Service, renderer *web.Renderer) *Handler {
	return &Handler{service: service, renderer: renderer}
}

type payablesPage struct {
	web.Base
	Payables []Payable
}

type paymentsPage struct {
	web.Base
	Payments []Payment
}

type paymentFormPage struct {
	web.Base
	Suppliers []SupplierOption
	In        CreatePaymentInput
	Today     string
	Errors    *form.FieldError
}

// ListPayables 处理 GET /payables。
func (h *Handler) ListPayables(w http.ResponseWriter, r *http.Request) {
	payables, err := h.service.Payables(r.Context(), payableLimit)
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

// ListPayments 处理 GET /payments。
func (h *Handler) ListPayments(w http.ResponseWriter, r *http.Request) {
	payments, err := h.service.Payments(r.Context(), paymentLimit)
	if err != nil {
		log.Printf("finance: 查询付款单失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	if err := h.renderer.Render(w, "payment_list.html", paymentsPage{
		Base:     web.Base{Title: "付款单", User: web.UserFromContext(r.Context())},
		Payments: payments,
	}); err != nil {
		log.Printf("finance: 渲染付款单页失败: %v", err)
	}
}

// NewPaymentForm 处理 GET /payments/new。
func (h *Handler) NewPaymentForm(w http.ResponseWriter, r *http.Request) {
	suppliers, err := h.service.SupplierOptions(r.Context(), supplierLimit)
	if err != nil {
		log.Printf("finance: 加载供应商选项失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	h.renderForm(w, http.StatusOK, paymentFormPage{
		Base:      web.Base{Title: "登记付款", User: web.UserFromContext(r.Context())},
		Suppliers: suppliers,
		Today:     time.Now().Format("2006-01-02"),
	})
}

// CreatePayment 处理 POST /payments，成功则 303 跳到付款列表。
func (h *Handler) CreatePayment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单数据无法解析", http.StatusBadRequest)
		return
	}

	in := CreatePaymentInput{
		SupplierID: r.PostFormValue("supplier_id"),
		Amount:     r.PostFormValue("amount"),
		PaidAt:     r.PostFormValue("paid_at"),
		Method:     r.PostFormValue("method"),
		Remark:     r.PostFormValue("remark"),
	}

	createdBy := "system"
	if u := web.UserFromContext(r.Context()); u != nil && u.Username != "" {
		createdBy = u.Username
	}

	paymentNo, err := h.service.CreatePayment(r.Context(), in, createdBy)
	if err == nil {
		log.Printf("finance: 登记付款成功 %s", paymentNo)
		http.Redirect(w, r, "/payments", http.StatusSeeOther)
		return
	}

	var fieldErr *form.FieldError
	switch {
	case errors.As(err, &fieldErr):
		h.renderWithError(w, r, http.StatusBadRequest, in, fieldErr)

	case errors.Is(err, ErrSupplierUnavailable):
		fe := form.New()
		fe.Add("supplier_id", "所选供应商已停用或不存在，请刷新后重新选择")
		h.renderWithError(w, r, http.StatusBadRequest, in, fe)

	case errors.Is(err, ErrAmountExceedsDebt):
		// 这条错误信息里带有"当前未结应付合计"，属于用户需要看到的业务信息，
		// 可以直接展示（不含任何内部实现细节）。
		fe := form.New()
		fe.Add("amount", err.Error())
		h.renderWithError(w, r, http.StatusBadRequest, in, fe)

	default:
		log.Printf("finance: 登记付款失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
	}
}

func (h *Handler) renderWithError(w http.ResponseWriter, r *http.Request, status int, in CreatePaymentInput, errs *form.FieldError) {
	suppliers, err := h.service.SupplierOptions(r.Context(), supplierLimit)
	if err != nil {
		log.Printf("finance: 加载供应商选项失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	h.renderForm(w, status, paymentFormPage{
		Base:      web.Base{Title: "登记付款", User: web.UserFromContext(r.Context())},
		Suppliers: suppliers,
		In:        in,
		Today:     time.Now().Format("2006-01-02"),
		Errors:    errs,
	})
}

func (h *Handler) renderForm(w http.ResponseWriter, status int, data paymentFormPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.renderer.Render(w, "payment_new.html", data); err != nil {
		log.Printf("finance: 渲染登记付款页失败: %v", err)
	}
}
