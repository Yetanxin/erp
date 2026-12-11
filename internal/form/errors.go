// Package form 提供表单校验错误的通用载体。
//
// 为什么单独抽一个包，而不是每个业务模块各写一份：
// 每个模块的 service 都要"按字段收集错误 → 交给模板渲染到对应输入框下方"，
// 这个结构（字段名 → 提示语）与业务无关，写两遍就会出现两份逐渐走偏的实现。
// 抽取时点选择"第二个模块出现时"，而不是一开始就抽象——
// 只有一个使用者时无法判断哪些是共性，容易把抽象做错。
package form

// FieldError 保存"字段名 → 错误提示"的映射。
type FieldError struct {
	Fields map[string]string
}

// New 创建一个空的字段错误集合。
func New() *FieldError {
	return &FieldError{Fields: make(map[string]string, 4)}
}

func (e *FieldError) Error() string {
	return "表单校验未通过"
}

// Add 记录某字段的错误提示。同一字段只保留第一条（先发现的通常最根本）。
func (e *FieldError) Add(field, msg string) {
	if _, exists := e.Fields[field]; exists {
		return
	}
	e.Fields[field] = msg
}

// Get 供模板调用：{{with .Errors.Get "sku"}}...
//
// 接收者允许为 nil：表单第一次打开时没有错误对象，这时模板里 .Errors 是 nil，
// 方法返回空字符串而不是 panic。
func (e *FieldError) Get(field string) string {
	if e == nil {
		return ""
	}
	return e.Fields[field]
}

// Any 表示是否存在任何错误，用于 service 决定是否继续往下走。
func (e *FieldError) Any() bool {
	return e != nil && len(e.Fields) > 0
}
