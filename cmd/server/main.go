// 命令入口：把配置、数据库、HTTP 路由装配起来并启动服务。
//
// 这个包刻意保持"薄"：只做装配（wiring），不写业务规则。
// 好处是任何人打开 main.go 就能看清"这个系统由哪几块组成、依赖谁"，
// 排查启动类问题只需要看这一个文件。
package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/Yetanxin/erp/internal/config"
	"github.com/Yetanxin/erp/internal/store"
)

// main 的执行顺序就是服务的"启动依赖链"：
// 读配置 → 连数据库 → 注册路由 → 监听端口。
// 任何一步失败都直接退出，绝不带着半残状态继续跑。
func main() {
	// 1) 读配置。失败时 log.Fatalf 会打印原因并以非 0 状态码退出，
	// 这样 systemd / 容器编排能看到"启动失败"，而不是一个看似健康实则缺配置的进程。
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2) 连数据库。传入 context.Background() 作为根 context，
	// 之后所有请求的 context 都从它派生，方便将来统一控制超时/取消。
	ctx := context.Background()
	db, err := store.Open(ctx, cfg.DSN)
	if err != nil {
		// 只打印错误本身，绝不打印 cfg.DSN：DSN 里有明文密码，
		// 一旦写进日志文件，日志就成了泄露点。
		log.Fatalf("初始化数据库失败: %v", err)
	}
	// defer 在这里的作用是"进程退出前关闭连接池"。
	// 注意 ListenAndServe 会一直阻塞，正常情况下只有进程被杀时才执行到这里；
	// 后面加优雅关闭（signal + Shutdown）时，这一段才会真正起作用。
	defer db.Close()

	// 3) 注册路由。集中在一处注册的意义：
	// 以后加鉴权/日志中间件，只需要在这里包一层，不必去每个 handler 里改代码。
	// 用第二参数传 db 而不是用全局变量，是为了让依赖关系显式化：
	// 看 handleHealth 的签名就知道它需要数据库，也便于测试时传入 mock。
	mux := http.NewServeMux()

	// "GET /healthz" 是 Go 1.22 起 ServeMux 支持的方法+路径模式写法。
	// 好处：POST /healthz 会被标准库自动判为 405 Method Not Allowed，
	// 不需要在 handler 内部手写 if r.Method != http.MethodGet 这种校验。
	mux.HandleFunc("GET /healthz", handleHealth(db))

	// 4) 构造 http.Server 并监听。
	// 不直接用 http.ListenAndServe(addr, mux) 是因为那样无法设置下面这些超时。
	srv := &http.Server{
		Addr:    cfg.Addr,
		Handler: mux,

		// ReadHeaderTimeout 限制"读请求头"的最长时间。
		// 不设它会有一个真实风险：攻击者用极慢的速率发送请求头（Slowloris 攻击），
		// 每条连接都能被拖住很久，少量连接即可耗尽服务端的连接资源。
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("erp server listening on %s", cfg.Addr)

	// ListenAndServe 只有在出错时才会返回（正常运行时永远阻塞）。
	// http.ErrServerClosed 是"被主动关闭"的预期错误（如调用 Shutdown），
	// 不应当当作启动失败，所以要把它排除掉。
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("服务异常退出: %v", err)
	}
}

// handleHealth 返回一个健康检查 handler。
//
// 为什么这几十行里要检查数据库？
// 因为"进程活着"和"服务可用"是两件事。数据库断了，页面全都打不开，
// 但进程仍在跑——这时如果探活接口还返回 200，负载均衡/监控会认为一切正常，
// 问题就被藏起来了。因此依赖不可用时应返回 503 Service Unavailable。
//
// 采用"返回 handler 函数"的闭包写法（而不是在 handler 里访问全局 db），
// 是为了把依赖作为参数传入：依赖显式可见、可测试、可并发安全地共享同一个连接池。
func handleHealth(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 用 r.Context() 而不是 context.Background()：
		// 客户端一旦断开连接，这个 context 会被取消，查询也会跟着尽快结束，不白占数据库资源。
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		// 先写 Content-Type（还可以写多个响应头），但此时还没有"发送"响应。
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")

		// PingContext 只做一次轻量探活：从池里取一条连接并确认可用
		// （池中连接失效时会自动新建一条）。它不执行任何业务 SQL。
		if err := db.PingContext(ctx); err != nil {
			// 具体错误（可能是 "Access denied"、"Unknown database"、超时）
			// 只写服务端日志，不返回给客户端——避免把内部拓扑、库名、账号信息暴露出去。
			log.Printf("healthz: 数据库探活失败: %v", err)
			// 注意顺序：WriteHeader 必须在 Write 之前调用，
			// 否则第一次 Write 会自动补一个 200，之后再调 WriteHeader 只会打印
			// "superfluous WriteHeader call" 警告，状态码已经改不了了。
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "db: unavailable\n")
			return
		}

		w.WriteHeader(http.StatusOK)
		// 忽略 Write 返回的错误：响应体极短且已确定，写失败只可能是客户端已断开，
		// 此时也无处可报，吞掉比在日志里刷噪声更合适。
		_, _ = io.WriteString(w, "ok\n")
	}
}
