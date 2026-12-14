package finance

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Yetanxin/erp/internal/platform/form"
	"github.com/Yetanxin/erp/internal/platform/web"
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

// ---- 核销 ----

type writeOffPage struct {
	web.Base
	Payment  Payment
	Payables []Payable
	Inputs   map[int64]string // 校验失败时回填用户填过的金额
	Message  string
}

// WriteOffForm 处理 GET /payments/{id}/write-off。
func (h *Handler) WriteOffForm(w http.ResponseWriter, r *http.Request) {
	id, ok := paymentIDFromPath(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	h.renderWriteOff(w, r, id, http.StatusOK, "", nil)
}

// CreateWriteOff 处理 POST /payments/{id}/write-off。
func (h *Handler) CreateWriteOff(w http.ResponseWriter, r *http.Request) {
	id, ok := paymentIDFromPath(r)
	if !ok {
		http.NotFound(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单数据无法解析", http.StatusBadRequest)
		return
	}

	// 表单字段名是 alloc_<应付单ID>，这里还原成 map。
	inputs := make(map[int64]string)
	for key, values := range r.PostForm {
		if !strings.HasPrefix(key, "alloc_") || len(values) == 0 {
			continue
		}
		payableID, err := strconv.ParseInt(strings.TrimPrefix(key, "alloc_"), 10, 64)
		if err != nil || payableID <= 0 {
			continue
		}
		inputs[payableID] = values[0]
	}

	createdBy := "system"
	if u := web.UserFromContext(r.Context()); u != nil && u.Username != "" {
		createdBy = u.Username
	}

	total, err := h.service.CreateWriteOff(r.Context(), id, inputs, createdBy)
	if err == nil {
		log.Printf("finance: 付款单 %d 核销成功，本次合计 %s", id, total)
		http.Redirect(w, r, "/payments", http.StatusSeeOther)
		return
	}

	var fieldErr *form.FieldError
	switch {
	case errors.As(err, &fieldErr):
		h.renderWriteOff(w, r, id, http.StatusBadRequest, fieldErr.Get("alloc"), inputs)

	case errors.Is(err, ErrNoWriteOffLines):
		h.renderWriteOff(w, r, id, http.StatusBadRequest, "请至少填写一条核销金额", inputs)

	case errors.Is(err, ErrPaymentNotOpen):
		h.renderWriteOff(w, r, id, http.StatusConflict, "该付款单已核销完毕或已撤销", inputs)

	case errors.Is(err, ErrPayableNotOpen):
		h.renderWriteOff(w, r, id, http.StatusConflict, "所选应付单已结清或不属于该供应商，请刷新后重试", inputs)

	case errors.Is(err, ErrAllocExceedsPayment):
		// 错误信息里带剩余可核销金额，是用户需要知道的业务信息。
		h.renderWriteOff(w, r, id, http.StatusBadRequest, err.Error(), inputs)

	case errors.Is(err, ErrAllocExceedsPayable):
		h.renderWriteOff(w, r, id, http.StatusBadRequest, "核销金额超过某张应付单的未结金额", inputs)

	default:
		log.Printf("finance: 核销失败 payment=%d: %v", id, err)
		http.Error(w, "核销失败，请稍后重试", http.StatusInternalServerError)
	}
}

func (h *Handler) renderWriteOff(w http.ResponseWriter, r *http.Request, id int64, status int, message string, inputs map[int64]string) {
	payment, err := h.service.PaymentByID(r.Context(), id)
	if errors.Is(err, ErrPaymentNotOpen) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("finance: 查询付款单 %d 失败: %v", id, err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	payables, err := h.service.OpenPayables(r.Context(), payment.SupplierID)
	if err != nil {
		log.Printf("finance: 查询未结应付失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	if inputs == nil {
		inputs = make(map[int64]string)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.renderer.Render(w, "write_off.html", writeOffPage{
		Base:     web.Base{Title: "核销付款", User: web.UserFromContext(r.Context())},
		Payment:  payment,
		Payables: payables,
		Inputs:   inputs,
		Message:  message,
	}); err != nil {
		log.Printf("finance: 渲染核销页失败: %v", err)
	}
}

func paymentIDFromPath(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}
