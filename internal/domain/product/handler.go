package product

import (
	"errors"
	"log"
	"net/http"

	"github.com/Yetanxin/erp/internal/platform/form"
	"github.com/Yetanxin/erp/internal/platform/web"
)

// listLimit 是列表页一次展示的最大条数。以后做分页时它会变成每页大小。
const listLimit = 200

// Handler 负责"HTTP 层"：解析请求、调用 service、写出响应。
// 它不写 SQL，也不做业务校验——那些属于 service 和 repo。
type Handler struct {
	service  *Service
	renderer *web.Renderer
}

// NewHandler 用参数注入依赖，而不是在包里 new 全局对象。
// 好处：依赖关系一眼可见，测试时可以传假实现，不会因为全局状态在测试之间串味。
func NewHandler(service *Service, renderer *web.Renderer) *Handler {
	return &Handler{service: service, renderer: renderer}
}

// listPage 是列表模板的数据载体。
//
// 嵌入 web.Base：它提供 Title 与 User（当前登录用户），
// 模板里仍可直接写 {{.Title}} / {{.User}}，因为 Go 的字段提升会让它们像本结构体的字段一样可访问。
type listPage struct {
	web.Base
	Products []Product
}

// formPage 是新增商品表单的数据载体。
//
// In 保存"用户刚提交的原始值"（未清洗），这样校验失败重新渲染时，
// 用户不需要把已经填好的内容再输一遍。
type formPage struct {
	web.Base
	In     CreateInput
	Errors *form.FieldError
}

// List 处理 GET /products。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	// 把请求的 context 一路传下去：客户端关掉页面时查询会随之取消。
	products, err := h.service.List(r.Context(), listLimit)
	if err != nil {
		log.Printf("product: 查询商品列表失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
		return
	}

	if err := h.renderer.Render(w, "product_list.html", listPage{
		Base:     web.Base{Title: "商品列表", User: web.UserFromContext(r.Context())},
		Products: products,
	}); err != nil {
		log.Printf("product: 渲染商品列表页失败: %v", err)
	}
}

// NewForm 处理 GET /products/new，输出空表单。
func (h *Handler) NewForm(w http.ResponseWriter, r *http.Request) {
	h.renderForm(w, r, http.StatusOK, formPage{Base: web.Base{Title: "新增商品", User: web.UserFromContext(r.Context())}})
}

// Create 处理 POST /products。
//
// 用的是 PRG（Post/Redirect/Get）模式：
//   成功 → 303 跳转到列表页，浏览器地址栏变成 GET /products。
// 为什么必须这样？如果直接返回列表页 HTML，用户按 F5 会**重复提交**同一张表单，
// 结果是重复创建商品。PRG 把"提交"和"展示"拆成两个独立请求，刷新只重放 GET。
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	// 限制请求体大小，防止有人构造超大表单把内存撑爆。
	// 1MB 对商品表单绰绰有余。
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	if err := r.ParseForm(); err != nil {
		// 解析失败通常是请求体超限或格式不对，属于客户端问题。
		http.Error(w, "表单数据无法解析", http.StatusBadRequest)
		return
	}

	in := CreateInput{
		SKU:           r.PostFormValue("sku"),
		Name:          r.PostFormValue("name"),
		Spec:          r.PostFormValue("spec"),
		Unit:          r.PostFormValue("unit"),
		Category:      r.PostFormValue("category"),
		PurchasePrice: r.PostFormValue("purchase_price"),
		SalePrice:     r.PostFormValue("sale_price"),
		SafetyStock:   r.PostFormValue("safety_stock"),
		Remark:        r.PostFormValue("remark"),
	}

	id, err := h.service.Create(r.Context(), in)
	if err == nil {
		log.Printf("product: 新增商品成功 id=%d sku=%s", id, in.SKU)
		// 303 而不是 301/302：303 明确告诉浏览器"接下来用 GET 访问新地址"，
		// 这样刷新不会重发 POST。
		http.Redirect(w, r, "/products", http.StatusSeeOther)
		return
	}

	// 错误分三类处理：字段校验 / 业务冲突 / 系统故障。
	var fieldErr *form.FieldError
	switch {
	case errors.As(err, &fieldErr):
		// 校验失败：重新渲染表单并标红，HTTP 400。
		h.renderForm(w, r, http.StatusBadRequest, formPage{
			Base:   web.Base{Title: "新增商品", User: web.UserFromContext(r.Context())},
			In:     in,
			Errors: fieldErr,
		})

	case errors.Is(err, ErrSKUExists):
		// 编码重复：这是"和已有数据冲突"，语义上更接近 409 Conflict。
		// 提示挂在 sku 字段上，用户体验上和校验错误一致。
		dupErr := form.New()
		dupErr.Add("sku", "该商品编码已存在，请换一个")
		h.renderForm(w, r, http.StatusConflict, formPage{
			Base:   web.Base{Title: "新增商品", User: web.UserFromContext(r.Context())},
			In:     in,
			Errors: dupErr,
		})

	default:
		log.Printf("product: 新增商品失败: %v", err)
		http.Error(w, "服务暂时不可用，请稍后重试", http.StatusInternalServerError)
	}
}

// renderForm 统一处理"渲染表单页"这件事，避免在多个分支里重复设置响应头。
func (h *Handler) renderForm(w http.ResponseWriter, r *http.Request, status int, data formPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := h.renderer.Render(w, "product_new.html", data); err != nil {
		log.Printf("product: 渲染新增商品页失败: %v", err)
	}
}
