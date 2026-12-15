// Package config 负责把"外部世界的配置"翻译成进程内可用的结构体。
//
// 三条设计原则：
//  1. 单一来源：同一个配置项只有一个权威来源（环境变量），代码里不放"临时改一下"的硬编码；
//  2. 敏感信息不落代码：数据库密码只通过环境变量 / .env 传入，绝不写进 .go 文件；
//  3. 启动即失败：配置缺失或不合法时进程直接退出，而不是带着坏配置跑起来等第一个请求炸。
package config

import ( 
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config 只放"进程启动时必须知道"的东西。
//
// 为什么业务配置（仓库编号、税率、单据前缀）不放在这里？
// 因为那些值在系统运行中会被管理员修改，必须存数据库并支持热更新；
// 而监听端口、数据库地址这类东西改一次就要重启进程，天然属于"启动参数"。
type Config struct {
	// Addr 是 HTTP 监听地址，形如 ":8080"。
	// 只写 ":8080" 表示监听本机所有网卡；写 "127.0.0.1:8080" 则只允许本机访问。
	// 开发时两者都行，部署到 Linux 后通常写成 ":8080" 并靠防火墙/安全组控制来源。
	Addr string

	// DSN 是 MySQL 数据源串（Data Source Name），格式：
	//   用户名:密码@tcp(主机:端口)/数据库名?参数1=值1&参数2=值2
	// 因为里面含明文密码，它绝不能出现在日志、错误信息、监控上报里。
	DSN string

	// SysDSN 指向系统管理库（erp_sys），只有系统管理端（8081）需要。
	// 业务端不需要它：操作员登录查的是账套库自己的 users 表。
	SysDSN string

	// AdminAddr 是系统管理端的监听地址（默认 :8081），与业务端端口分开。
	AdminAddr string
}

// Load 按"环境变量 > .env 文件"的顺序读取配置并做校验。
//
// 为什么要分两层？
//   - 本地开发：每次启动前手动设置环境变量很麻烦，写进 .env 文件最省事；
//   - 生产环境：.env 文件容易跟着代码一起被打包/泄露，正确做法是由 systemd、
//     Docker、K8s 把真实环境变量注入进程。
//
// 两套机制共用同一份代码：.env 只是"环境变量的填充器"，且不覆盖已存在的环境变量，
// 所以生产环境只要不提供 .env 文件，就自动只认系统环境变量。
func Load() (Config, error) {
	// 先尝试填充 .env。文件不存在不算错误（生产环境本来就没有）。
	if err := loadDotEnv(".env"); err != nil {
		return Config{}, err
	}

	cfg := Config{
		// PORT 没配时给 8080 默认值，方便第一次跑起来。
		Addr: ":" + getenv("PORT", "8080"),
		// DB_DSN 没有默认值：数据库地址没有"合理猜测"的余地，
		// 猜错了会连到别的环境（甚至生产库），所以缺失就直接报错。
		DSN: os.Getenv("DB_DSN"),
		// SYS_DSN 可选：配置了才能"登录时选账套"；不配就退化为单账套。
		SysDSN: os.Getenv("SYS_DSN"),
	}

	if cfg.DSN == "" {
		return Config{}, errors.New("环境变量 DB_DSN 未配置（可复制 .env.example 为 .env 后填写）")
	}

	return cfg, nil
}

// LoadAdmin 读系统管理端需要的配置。
//
// 单独一个函数而不是给 Load 加参数：业务端不该因为"没配 SYS_DSN"而启动失败，
// 管理端也不该依赖业务库是否可用——两个进程的必需配置本来就不同。
func LoadAdmin() (Config, error) {
	if err := loadDotEnv(".env"); err != nil {
		return Config{}, err
	}

	cfg := Config{
		Addr:   ":" + getenv("ADMIN_PORT", "8081"),
		SysDSN: os.Getenv("SYS_DSN"),
	}

	if cfg.SysDSN == "" {
		return Config{}, errors.New("环境变量 SYS_DSN 未配置（系统管理库 erp_sys 的连接串）")
	}
	return cfg, nil
}

// loadDotEnv 解析一个极简的 KEY=VALUE 文本文件。
//
// 支持的规则只有四条：
//  1. 忽略空行；
//  2. 忽略以 # 开头的注释行；
//  3. 一行一个 KEY=VALUE，按第一个 = 切分（值里可以再出现 =，例如 DSN 里的参数）；
//  4. 值两端的单/双引号会被去掉，方便写含空格的值。
//
// 为什么不引第三方库（如 godotenv）？
// 因为这四条规则用 bufio.Scanner + strings.Cut 不到 40 行就能写完，
// 自己能解释清楚每一个分支，比多一个依赖更划算。
// 代价是：不支持多行值、不支持变量嵌套展开（$VAR）——本项目的配置不需要这些。
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// 文件不存在是正常情况：说明配置由系统环境变量提供。
			return nil
		}
		return fmt.Errorf("打开 %s 失败: %w", path, err)
	}
	defer f.Close() // 确保函数返回时关闭文件句柄，避免句柄泄漏

	scanner := bufio.NewScanner(f)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// strings.Cut 按第一个 "=" 切成左右两半，比 strings.Split 更安全：
		// Split("a=b=c", "=") 会得到 3 段，而我们只需要 key 和"剩下的全部"。
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%s 第 %d 行格式错误，应为 KEY=VALUE", path, lineNo)
		}

		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`) // 去掉值两端的引号
		if key == "" {
			return fmt.Errorf("%s 第 %d 行的 KEY 为空", path, lineNo)
		}

		// 关键：真实环境变量优先，已存在就不覆盖。
		// 否则生产环境机器上误留一个 .env 文件，就会把系统注入的正确配置顶掉。
		if _, exists := os.LookupEnv(key); exists {
			continue
		}

		// os.Setenv 修改的是当前进程的环境副本，不影响系统设置，进程退出即消失。
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("设置环境变量 %s 失败: %w", key, err)
		}
	}

	// Scanner 读取过程中可能出错（例如文件读取中断），必须显式检查。
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	return nil
}

// getenv 读取环境变量，为空时返回调用方给的默认值。
// 注意"空字符串"和"未设置"在这里视为同一种情况，因为两者都无法表达有效配置。
func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
