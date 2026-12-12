// Package docno 是"单据号生成器"的唯一实现，供各业务域共用。
//
// 为什么抽成独立包：单号规则一旦分叉（采购用一种、财务用另一种），
// 对账时人就得记住两套规则。现在 PO/PR/AP/PY 全部走同一套：
//
//	<前缀><yyyyMMdd>-<4 位当日序号>   例如 PO20261212-0001
//
// 为什么函数要接收 *sql.Tx 而不是 *sql.DB：
// 取号必须和"写单据"在同一个事务里。如果取号单独提交，
// 一旦后续写单据失败，这个序号就被永久消耗了（单号出现空洞），
// 单据失败回滚时序号也应一起回滚。
package docno

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Next 在事务内分配下一个单号。
//
// 串行化原理：
//   - 当天第一次调用：INSERT 一行 (doc_type, biz_date, 1)；
//   - 之后的调用：ON DUPLICATE KEY UPDATE seq = seq + 1。
//
// UPDATE 会对该行加排他锁并保持到事务提交，所以并发的第二个请求会在这一句上等待，
// 拿到的一定是递增且不重复的序号。
func Next(ctx context.Context, tx *sql.Tx, docType string) (string, error) {
	bizDate := time.Now().Format("2006-01-02")

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO doc_no_seq (doc_type, biz_date, seq) VALUES (?, ?, 1)
		ON DUPLICATE KEY UPDATE seq = seq + 1`, docType, bizDate); err != nil {
		return "", fmt.Errorf("分配单据序号: %w", err)
	}

	var seq int64
	if err := tx.QueryRowContext(ctx, `
		SELECT seq FROM doc_no_seq WHERE doc_type = ? AND biz_date = ?`,
		docType, bizDate).Scan(&seq); err != nil {
		return "", fmt.Errorf("读取单据序号: %w", err)
	}

	return fmt.Sprintf("%s%s-%04d", docType, strings.ReplaceAll(bizDate, "-", ""), seq), nil
}
