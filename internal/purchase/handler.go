package purchase

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"

	"github.com/Yetanxin/erp/internal/form"
	"github.com/Yetanxin/erp/internal/web"
)

const listLimit = 200

// Handler 是采购模块的 HTTP 层。
type Handler struct {
	service  *Service
	renderer *web.Renderer
}

func NewHandler(service *Service, renderer *web.Renderer) *Handler {
	return &Handler{service: service, renderer: renderer}
}

type listPage struct {
	Title  string
	Orders []Order
}

type detailPage struct {
	Title string
	Order Order
	Items []Item
}

// formRow 是"新建订单"表单里的一行明细。
// Index 从 1 开始，用来拼表单字段名（product_id_1 / quantity_1 / unit_price_1）。
type formRow struct {
	Index     int
	ProductID string
	Quantity  string
	UnitPrice string
}

type formPage struct {
	Title      string
	Suppliers  []SupplierOption
	Products   []ProductOption
	SupplierID string
	Remark     string
	Rows       []formRow
	Errors     *form.FieldError
}

// emptyRows 生成 MaxRows 个空行，保证页面上一开始就有可填的行。
func emptyRows() []formRow {
	rows := make([]formRow, 0, MaxRows)
	for i := 1; i <= MaxRows; i++ {
		rows = append(rows, formRow{Index: i})
	}
	return rows
}

// List 处理 GET /purchase-orders。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	orders, err := h.service.List(r.Context(), listLimit)
	if err != nil {
		log.Printf("purchase: 查询采购订单列表失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}
	if err := h.renderer.Render(w, "purchase_order_list.html", listPage{
		Title:  "采购订单",
		Orders: orders,
	}); err != nil {
		log.Printf("purchase: 渲染采购订单列表失败: %v", err)
	}
}

// NewForm 处理 GET /purchase-orders/new。
func (h *Handler) NewForm(w http.ResponseWriter, r *http.Request) {
	products, suppliers, err := h.service.FormOptions(r.Context())
	if err != nil {
		log.Printf("purchase: 加载表单选项失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}
	h.renderForm(w, http.StatusOK, formPage{
		Title:     "新建采购订单",
		Suppliers: suppliers,
		Products:  products,
		Rows:      emptyRows(),
	})
}

// Create 处理 POST /purchase-orders，成功则 303 跳到详情页。
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单数据无法解析", http.StatusBadRequest)
		return
	}

	// 把表单里的 5 行原样收集起来：既用于校验，也用于校验失败时回填。
	rows := make([]formRow, 0, MaxRows)
	lines := make([]LineInput, 0, MaxRows)
	for i := 1; i <= MaxRows; i++ {
		row := formRow{
			Index:     i,
			ProductID: r.PostFormValue(fmt.Sprintf("product_id_%d", i)),
			Quantity:  r.PostFormValue(fmt.Sprintf("quantity_%d", i)),
			UnitPrice: r.PostFormValue(fmt.Sprintf("unit_price_%d", i)),
		}
		rows = append(rows, row)
		lines = append(lines, LineInput{
			ProductID: row.ProductID,
			Quantity:  row.Quantity,
			UnitPrice: row.UnitPrice,
		})
	}

	in := CreateInput{
		SupplierID: r.PostFormValue("supplier_id"),
		Remark:     r.PostFormValue("remark"),
		Lines:      lines,
	}

	id, orderNo, err := h.service.Create(r.Context(), in)
	if err == nil {
		log.Printf("purchase: 新建采购订单成功 id=%d no=%s", id, orderNo)
		// PRG：跳转到详情页，刷新不会重复建单。
		http.Redirect(w, r, fmt.Sprintf("/purchase-orders/%d", id), http.StatusSeeOther)
		return
	}

	// 错误分类：字段校验 / 主数据不可用 / 系统异常。
	var fieldErr *form.FieldError
	switch {
	case errors.As(err, &fieldErr):
		h.renderWithError(w, r, http.StatusBadRequest, in, rows, fieldErr)

	case errors.Is(err, ErrSupplierUnavailable):
		fe := form.New()
		fe.Add("supplier_id", "所选供应商已停用或不存在，请刷新页面后重新选择")
		h.renderWithError(w, r, http.StatusBadRequest, in, rows, fe)

	case errors.Is(err, ErrProductUnavailable):
		fe := form.New()
		fe.Add("lines", "所选商品已停用或不存在，请刷新页面后重新选择")
		h.renderWithError(w, r, http.StatusBadRequest, in, rows, fe)

	default:
		log.Printf("purchase: 新建采购订单失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
	}
}

// Detail 处理 GET /purchase-orders/{id}。
func (h *Handler) Detail(w http.ResponseWriter, r *http.Request) {
	// PathValue 来自 Go 1.22 的路径参数写法：路由注册成 "GET /purchase-orders/{id}"。
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}

	order, err := h.service.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("purchase: 查询采购订单 %d 失败: %v", id, err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	items, err := h.service.Items(r.Context(), id)
	if err != nil {
		log.Printf("purchase: 查询采购订单 %d 明细失败: %v", id, err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	if err := h.renderer.Render(w, "purchase_order_detail.html", detailPage{
		Title: "采购订单 " + order.OrderNo,
		Order: order,
		Items: items,
	}); err != nil {
		log.Printf("purchase: 渲染采购订单详情失败: %v", err)
	}
}

// renderWithError 重新渲染表单：既要带上错误提示，也要回填用户填过的内容。
func (h *Handler) renderWithError(w http.ResponseWriter, r *http.Request, status int, in CreateInput, rows []formRow, errs *form.FieldError) {
	// 重新查下拉框数据：期间可能有商品被停用，用最新的列表避免用户重复提交同样的错误。
	products, suppliers, err := h.service.FormOptions(r.Context())
	if err != nil {
		log.Printf("purchase: 加载表单选项失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}
	h.renderForm(w, status, formPage{
		Title:      "新建采购订单",
		Suppliers:  suppliers,
		Products:   products,
		SupplierID: in.SupplierID,
		Remark:     in.Remark,
		Rows:       rows,
		Errors:     errs,
	})
}

func (h *Handler) renderForm(w http.ResponseWriter, status int, data formPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.renderer.Render(w, "purchase_order_new.html", data); err != nil {
		log.Printf("purchase: 渲染新建采购订单页失败: %v", err)
	}
}
