// Package db 把迁移脚本与种子数据**编译进二进制**。
//
// 为什么要在 db 目录放一个 .go 文件：
//   //go:embed 只能引用「当前文件所在目录及其子目录」下的文件，
//   internal/ 下的包没法 import 到仓库根的 db/。
//   把 db 本身变成一个包，就能在任何地方 import 它并取到 SQL 文件，
//   同时保持"部署只拷一个二进制"（服务器上不需要这些 .sql）。
package db

import "embed"

// FS 包含账套库/系统库的迁移与种子。
//
//	migrations/set  每个账套库都要执行
//	migrations/sys  系统库执行一次
//	seeds/set       账套库初始化数据（按需由代码挑选使用）
//	seeds/sys       系统库初始化数据
//
//go:embed migrations/set/*.sql migrations/sys/*.sql seeds/set/*.sql seeds/sys/*.sql
var FS embed.FS
