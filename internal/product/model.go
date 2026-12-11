// Package product 是"商品"业务域。
//
// 包内分层：handler.go（HTTP）→ repo.go（SQL）。
// *** 暂时没有 service.go ***：本步骤只有一个纯查询，没有任何业务规则和事务，
// 硬加一层只做转发的 service 只会让调用链多一跳、增加理解成本。
// 等到做"新增/编辑商品"（SKU 唯一性校验、默认值、状态变更）时再引入 service.go，
// 那时它才有真实的职责：承载业务规则与事务边界。
package product

// Product 是商品的"读模型"，字段与 products 表列一一对应。
//
// 命名对照：结构体字段用 Go 风格的大写开头（导出），SQL 列用下划线，
// 两者的映射在 repo.go 的 Scan 里逐列显式写出，不做反射/标签映射。
// 显式写的好处是：列改名时编译期不会报错，但 Scan 会立刻在运行期炸掉，
// 比隐式映射更容易定位问题。
type Product struct {
	ID       int64
	SKU      string
	Name     string
	Spec     string
	Unit     string
	Category string

	// 金额与数量用 string 承接 DECIMAL，而不是 float64。
	//
	// 原因：DECIMAL 是精确的十进制表示（如 12.3400），一旦扫进 float64 就重新变成
	// 二进制近似值，等于把"数据库里已经解决的精度问题"在应用层又引入一遍。
	// database/sql 默认把 DECIMAL 以 []byte 返回，扫进 string 是零精度损失的。
	//
	// 代价：后续做"金额合计"时需要转成定点数运算（自己实现或引 shopspring/decimal），
	// 这一步等真正做到汇总计算时再处理，现在展示原值即可。
	PurchasePrice string
	SalePrice     string
	SafetyStock   string

	// Status 1=启用 0=停用。用 int 承接 TINYINT 足够，模板里通过 Enabled() 判断。
	Status int
}

// Enabled 让模板可以直接写 {{if .Enabled}}，把"状态码的含义"留在 Go 侧，
// 避免模板里散落 eq .Status 1 这类魔法数字。
func (p Product) Enabled() bool {
	return p.Status == 1
}
