// Package migrate 按文件名字典序执行一个目录下的 .sql 脚本。
//
// 刻意做得很小：不记录 schema_migrations、不做版本比对。
// 因为它的调用点是"刚刚 CREATE DATABASE 出来的空库"——空库不需要版本判断，
// 全量执行一遍就是最新结构。
// 手工维护的老库仍沿用 README 里的做法（按编号逐个执行）。
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Apply 依次执行 dir 下的 *.sql，返回已执行的文件名（便于日志）。
//
// 调用方的连接必须开启 multiStatements：一个 .sql 文件里有多条语句。
// 业务运行时的连接**不要**开这个参数（会放大 SQL 注入的危害），
// 只在这里开一次，用完即关。
func Apply(ctx context.Context, db *sql.DB, fsys fs.FS, dir string) ([]string, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("读取迁移目录 %s: %w", dir, err)
	}

	files := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("迁移目录 %s 下没有 .sql 文件", dir)
	}
	sort.Strings(files) // 0001 < 0002 < … < 0010

	applied := make([]string, 0, len(files))
	for _, name := range files {
		body, err := fs.ReadFile(fsys, path.Join(dir, name))
		if err != nil {
			return applied, fmt.Errorf("读取 %s: %w", name, err)
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			return applied, fmt.Errorf("执行 %s 失败: %w", name, err)
		}
		applied = append(applied, name)
	}
	return applied, nil
}
