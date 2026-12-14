// Package decimal 提供"十进制字符串"的格式校验，全程不经过浮点数。
//
// 为什么单独抽出来：金额与数量的格式规则必须和数据库的 DECIMAL(p,s) 定义严格一致
// （products.purchase_price 是 DECIMAL(12,4)，purchase_order_items.quantity 是 DECIMAL(14,3)），
// 如果每个模块各写一份正则，某天改精度时必然会漏改一处，结果就是
// "页面能提交、数据库却报 1264 Out of range" 这种难查的问题。
//
// 注意：这里只做"格式是否合法"的判断，不做算术运算。
// 真正的金额计算交给 MySQL 的 DECIMAL 完成（见 purchase/repo.go 的说明）。
package decimal

import (
	"regexp"
	"strings"
)

var (
	// 非负价格：整数部分 0 或 1~8 位（不允许前导零如 012），小数最多 4 位。
	// 对应 DECIMAL(12,4)。
	rePrice = regexp.MustCompile(`^(0|[1-9]\d{0,7})(\.\d{1,4})?$`)

	// 非负数量：整数部分 0 或 1~11 位，小数最多 3 位。对应 DECIMAL(14,3)。
	reQty = regexp.MustCompile(`^(0|[1-9]\d{0,10})(\.\d{1,3})?$`)

	// 非负金额（精确到分）：整数部分 0 或 1~12 位，小数最多 2 位。
	// 对应付款单/应收应付这类 DECIMAL(14,2) 的金额字段。
	reMoney = regexp.MustCompile(`^(0|[1-9]\d{0,11})(\.\d{1,2})?$`)
)

// IsPrice 判断是否为合法的价格字符串（DECIMAL(12,4) 范围）。
func IsPrice(s string) bool {
	return rePrice.MatchString(s)
}

// IsQty 判断是否为合法的数量字符串（DECIMAL(14,3) 范围）。
func IsQty(s string) bool {
	return reQty.MatchString(s)
}

// IsMoney 判断是否为合法的金额字符串（DECIMAL(14,2) 范围，最多两位小数）。
func IsMoney(s string) bool {
	return reMoney.MatchString(s)
}

// IsZero 判断一个已经通过格式校验的十进制字符串是否等于 0。
//
// 之所以不用 strconv.ParseFloat(s, 64) == 0：
// 那会把字符串转成浮点数，"0.0001" 这类极小值在精度不足时会变成 0，
// 从而把合法输入误判为 0。这里只剥掉小数点，看是否全为 '0'。
func IsZero(s string) bool {
	for _, r := range strings.ReplaceAll(s, ".", "") {
		if r != '0' {
			return false
		}
	}
	return true
}
