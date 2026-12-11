package product

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrSKUExists 表示"商品编码重复"这一类业务失败。
//
// 为什么单独定义一个错误值，而不是把 MySQL 的 Error 1062 直接往上传？
// 因为上层（handler）不应该知道"数据库是 MySQL"这件事。repo 把驱动错误翻译成
// 这个领域错误，handler 只判断 errors.Is(err, ErrSKUExists)，
// 将来换数据库或改成先查缓存，上层代码不用动。
var ErrSKUExists = errors.New("商品编码已存在")

// CreateInput 是"新增商品"的输入，字段全是 string。
//
// 为什么不用 float64 装价格？见 model.go 的说明：DECIMAL 的精度不能在应用层丢掉。
// 校验阶段只检查格式，不把字符串解析成浮点数，插入时也原样传给驱动，
// 由 MySQL 自己把字符串精确转换成 DECIMAL。
type CreateInput struct {
	SKU           string
	Name          string
	Spec          string
	Unit          string
	Category      string
	PurchasePrice string
	SalePrice     string
	SafetyStock   string
	Remark        string
}

// 与 migrations/0001_init.sql 中的列长度保持一致。
// 这里是"第二道防线"：数据库会拒绝超长值并报错，但我们要在插入前给出人话提示。
const (
	skuMaxLen      = 32
	nameMaxLen     = 128
	specMaxLen     = 128
	unitMaxLen     = 16
	categoryMaxLen = 64
	remarkMaxLen   = 255
)

// 价格 DECIMAL(12,4)：整数最多 8 位、小数最多 4 位。
// 数量 DECIMAL(14,3)：整数最多 11 位、小数最多 3 位。
//
// 用正则校验格式而不是 strconv.ParseFloat，有两个好处：
//  1. 不经过浮点，不会引入精度误差；
//  2. 能精确限制"小数位数"，而 ParseFloat 对 0.00001 是接受还是拒绝无法表达。
var (
	rePrice = regexp.MustCompile(`^(0|[1-9]\d{0,7})(\.\d{1,4})?$`)
	reQty   = regexp.MustCompile(`^(0|[1-9]\d{0,10})(\.\d{1,3})?$`)
)

// FieldError 按字段收集校验错误，最终直接渲染到表单对应输入框下方。
type FieldError struct {
	Fields map[string]string
}

func (e *FieldError) Error() string {
	return "表单校验未通过"
}

// Get 供模板调用：{{with .Errors.Get "sku"}}...
//
// 接收者用指针且允许 nil：表单第一次打开时根本没有错误对象，
// 这时 .Errors 是 nil，方法返回空字符串而不是 panic。
func (e *FieldError) Get(field string) string {
	if e == nil {
		return ""
	}
	return e.Fields[field]
}

func (e *FieldError) add(field, msg string) {
	e.Fields[field] = msg
}

// Service 承载业务规则：校验、归一化、把数据库错误翻译成业务错误。
// 这一层不碰 HTTP，也不写 SQL，因此可以被单独的单元测试覆盖。
type Service struct {
	repo *Repo
}

func NewService(repo *Repo) *Service {
	return &Service{repo: repo}
}

// List 只是转发给 repo。
// 保留它的理由：service 是这个业务域对外的**唯一入口**，
// 如果列表绕过 service 直连 repo，模块边界就破了，以后给列表加"只看启用商品"
// 这类规则时还得回头改 handler。宁可多一跳空转发，也不要留两套入口。
func (s *Service) List(ctx context.Context, limit int) ([]Product, error) {
	return s.repo.List(ctx, limit)
}

// Create 校验并创建商品，返回新商品 ID。
func (s *Service) Create(ctx context.Context, in CreateInput) (int64, error) {
	clean, fieldErr := normalizeCreateInput(in)
	if fieldErr != nil {
		return 0, fieldErr
	}

	// 注意：这里**不做**"先按 SKU 查一次再插入"。
	// 那种写法在并发下仍然会重复（两个请求同时查不到、双双插入），
	// 唯一索引才是真正的防线；冲突时由 repo 把 1062 翻译成 ErrSKUExists。
	return s.repo.Create(ctx, clean)
}

// normalizeCreateInput 做三件事：去首尾空格、补默认值、逐字段校验。
// 返回"清洗后的输入"，因为写库必须用清洗后的值，而不是原始表单值。
func normalizeCreateInput(in CreateInput) (CreateInput, *FieldError) {
	errs := &FieldError{Fields: make(map[string]string, 4)}

	in.SKU = strings.TrimSpace(in.SKU)
	in.Name = strings.TrimSpace(in.Name)
	in.Spec = strings.TrimSpace(in.Spec)
	in.Unit = strings.TrimSpace(in.Unit)
	in.Category = strings.TrimSpace(in.Category)
	in.PurchasePrice = strings.TrimSpace(in.PurchasePrice)
	in.SalePrice = strings.TrimSpace(in.SalePrice)
	in.SafetyStock = strings.TrimSpace(in.SafetyStock)
	in.Remark = strings.TrimSpace(in.Remark)

	// 空值给默认值：价格和库存留空是常见操作，用户不该被迫填 0。
	if in.PurchasePrice == "" {
		in.PurchasePrice = "0"
	}
	if in.SalePrice == "" {
		in.SalePrice = "0"
	}
	if in.SafetyStock == "" {
		in.SafetyStock = "0"
	}

	// 长度用"字符数"（rune）而不是 len()（字节数）。
	// MySQL 的 VARCHAR(n) 中的 n 也是字符数，用字节数会把中文判得过严：
	// "商品"是 2 个字符但 6 个字节。
	checkLen := func(field, label, value string, max int) {
		if utf8.RuneCountInString(value) > max {
			errs.add(field, label+"最多 "+strconv.Itoa(max)+" 个字符")
		}
	}

	switch {
	case in.SKU == "":
		errs.add("sku", "商品编码不能为空")
	default:
		checkLen("sku", "商品编码", in.SKU, skuMaxLen)
	}

	if in.Name == "" {
		errs.add("name", "商品名称不能为空")
	} else {
		checkLen("name", "商品名称", in.Name, nameMaxLen)
	}

	if in.Unit == "" {
		errs.add("unit", "计量单位不能为空")
	} else {
		checkLen("unit", "计量单位", in.Unit, unitMaxLen)
	}

	checkLen("spec", "规格", in.Spec, specMaxLen)
	checkLen("category", "分类", in.Category, categoryMaxLen)
	checkLen("remark", "备注", in.Remark, remarkMaxLen)

	if !rePrice.MatchString(in.PurchasePrice) {
		errs.add("purchase_price", "采购价需为最多 8 位整数、4 位小数的非负数，如 12.3456")
	}
	if !rePrice.MatchString(in.SalePrice) {
		errs.add("sale_price", "销售价需为最多 8 位整数、4 位小数的非负数，如 19.9")
	}
	if !reQty.MatchString(in.SafetyStock) {
		errs.add("safety_stock", "安全库存需为最多 11 位整数、3 位小数的非负数")
	}

	if len(errs.Fields) > 0 {
		return in, errs
	}
	return in, nil
}
