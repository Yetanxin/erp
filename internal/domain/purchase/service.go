package purchase

import (
	"context"
	"strconv"
	"strings"

	"github.com/Yetanxin/erp/internal/platform/decimal"
	"github.com/Yetanxin/erp/internal/platform/form"
)

// MaxRows 是新建订单表单一次能填的明细行数。
//
// 为什么固定 5 行而不是做成"点一下加一行"？
// 那需要前端 JS 配合动态增删 DOM，属于"界面便利性"，与当前阶段要练的
// 事务、校验、快照这些核心能力无关。先用固定行数把业务链路跑通，
// 界面交互留到功能稳定之后再优化——这也是 ERP 实施里常见的取舍。
const MaxRows = 5

// LineInput 是一行明细的原始表单输入（全部是字符串）。
type LineInput struct {
	ProductID string
	Quantity  string
	UnitPrice string
}

// CreateInput 是建单的原始输入。
type CreateInput struct {
	SupplierID string
	Remark     string
	Lines      []LineInput
}

// Service 承载采购订单的业务规则。
type Service struct {
	repo *Repo
}

func NewService(repo *Repo) *Service {
	return &Service{repo: repo}
}

func (s *Service) List(ctx context.Context, limit int) ([]Order, error) {
	return s.repo.List(ctx, limit)
}

func (s *Service) Get(ctx context.Context, id int64) (Order, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) Items(ctx context.Context, orderID int64) ([]Item, error) {
	return s.repo.Items(ctx, orderID)
}

// FormOptions 返回新建订单所需的下拉框数据。
func (s *Service) FormOptions(ctx context.Context) ([]ProductOption, []SupplierOption, error) {
	products, err := s.repo.EnabledProducts(ctx, 500)
	if err != nil {
		return nil, nil, err
	}
	suppliers, err := s.repo.EnabledSuppliers(ctx, 500)
	if err != nil {
		return nil, nil, err
	}
	return products, suppliers, nil
}

// Create 校验输入并建单，返回单据 ID 与单号。
//
// createdBy 由 handler 从会话里取（当前登录用户名），不用表单值：
// 客户端提交的"创建人"不可信。
func (s *Service) Create(ctx context.Context, in CreateInput, createdBy string) (int64, string, error) {
	params, err := normalizeCreateInput(in)
	if err != nil {
		return 0, "", err
	}
	params.CreatedBy = createdBy
	return s.repo.Create(ctx, params)
}

// normalizeCreateInput 把"表单字符串"转换成"可入库的结构"，并做全部格式校验。
//
// 这里只判断"格式对不对"，不判断"存在不存在"：
// 供应商/商品是否启用的检查放在 repo 的事务里做，
// 因为那类检查必须和写入处于同一个一致性快照中（否则校验完就被别人停用了）。
func normalizeCreateInput(in CreateInput) (CreateParams, error) {
	errs := form.New()

	supplierID, err := strconv.ParseInt(strings.TrimSpace(in.SupplierID), 10, 64)
	if err != nil || supplierID <= 0 {
		errs.Add("supplier_id", "请选择供应商")
	}

	lines := make([]CreateLine, 0, len(in.Lines))
	seen := make(map[int64]bool, len(in.Lines))

	for i, raw := range in.Lines {
		row := i + 1 // 给用户看的行号从 1 开始

		productIDStr := strings.TrimSpace(raw.ProductID)
		if productIDStr == "" {
			continue // 空行视为未填写，直接跳过（允许只填部分行）
		}

		productID, err := strconv.ParseInt(productIDStr, 10, 64)
		if err != nil || productID <= 0 {
			errs.Add(fieldName("product_id", row), "请选择商品")
			continue
		}
		// V1.0 的简化规则：同一商品只能出现在一行。
		// 真实 ERP 通常会合并行（数量相加），但那要处理"单价不同"的情况，属于后续版本。
		if seen[productID] {
			errs.Add(fieldName("product_id", row), "同一商品只能填写一次")
			continue
		}
		seen[productID] = true

		quantity := strings.TrimSpace(raw.Quantity)
		switch {
		case quantity == "":
			errs.Add(fieldName("quantity", row), "请填写数量")
		case !decimal.IsQty(quantity):
			errs.Add(fieldName("quantity", row), "数量需为最多 11 位整数、3 位小数的非负数")
		case decimal.IsZero(quantity):
			// 数量为 0 的明细没有业务意义，只会给入库环节制造麻烦。
			errs.Add(fieldName("quantity", row), "数量必须大于 0")
		}

		unitPrice := strings.TrimSpace(raw.UnitPrice)
		if unitPrice == "" {
			unitPrice = "0" // 允许赠品/暂不定价，先按 0 记录
		}
		if !decimal.IsPrice(unitPrice) {
			errs.Add(fieldName("unit_price", row), "单价需为最多 8 位整数、4 位小数的非负数")
		}

		lines = append(lines, CreateLine{
			ProductID: productID,
			Quantity:  quantity,
			UnitPrice: unitPrice,
		})
	}

	// 无论其他字段是否已有错误，都要提示"没有明细"：
	// 否则当供应商也没选时，用户只看到供应商的提示，改完供应商再提交才被告知没填明细，
	// 形成"一次只报一个错"的往返体验。
	if len(lines) == 0 {
		errs.Add("lines", "至少填写一行商品明细")
	}

	if errs.Any() {
		return CreateParams{}, errs
	}

	return CreateParams{
		SupplierID: supplierID,
		Remark:     strings.TrimSpace(in.Remark),
		Lines:      lines,
	}, nil
}

// fieldName 生成"字段名 + 行号"，例如 quantity_2。
// handler 渲染模板时用同样的规则拼 key，两边必须一致（这也是把它抽成函数的原因）。
func fieldName(prefix string, row int) string {
	return prefix + "_" + strconv.Itoa(row)
}

// Approve 审核订单（草稿 → 已审核）。
// 这里不做额外校验：状态机与主数据校验必须和更新在同一个事务里，
// 所以它们都在 repo.Approve 内完成，service 只负责转发。
func (s *Service) Approve(ctx context.Context, id int64) error {
	return s.repo.Approve(ctx, id)
}

// Receive 确认入库（已审核 → 已完成），返回入库单号。
func (s *Service) Receive(ctx context.Context, id int64, createdBy string) (string, error) {
	return s.repo.Receive(ctx, id, createdBy)
}

// ReceiptByOrder 查询订单对应的入库单，供详情页展示。
func (s *Service) ReceiptByOrder(ctx context.Context, orderID int64) (ReceiptInfo, error) {
	return s.repo.ReceiptByOrder(ctx, orderID)
}
