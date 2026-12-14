// Package supplier 是"供应商"业务域，分层与 product 完全一致：
// handler（HTTP）→ service（规则/校验）→ repo（SQL）。
//
// 它比 product 简单：没有金额和数量字段，校验只剩必填与长度。
// 这种"结构相同、字段不同"的模块在 ERP 里非常多（客户、仓库、资金账户都是），
// 刻意保持同一套写法，是为了让人看懂一个模块就能看懂其余全部。
//
// 至于"要不要把这类基础资料模块抽象成通用 CRUD"：
// 现在只有两个模块，抽象不出稳定的共性，反而会把简单问题做复杂。
// 等出现第三、第四个几乎相同的模块时再抽（经验法则：rule of three）。
package supplier

// Supplier 是供应商的读模型，字段与 suppliers 表列一一对应。
type Supplier struct {
	ID      int64
	Code    string
	Name    string
	Contact string
	Phone   string
	Address string
	Remark  string
	Status  int // 1=启用 0=停用
}

// Enabled 让模板可以写 {{if .Enabled}}，把状态码含义留在 Go 侧。
func (s Supplier) Enabled() bool {
	return s.Status == 1
}
