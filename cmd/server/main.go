// 命令入口：把配置、数据库、模板、各业务模块的 handler 装配起来并启动服务。
//
// 这个包刻意保持"薄"：只做装配（wiring），不写业务规则、不写 SQL。
// 好处是任何人打开 main.go 就能看清"这个系统由哪几块组成、谁依赖谁"，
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

	"github.com/Yetanxin/erp/internal/domain/auth"
	"github.com/go-sql-driver/mysql"

	"github.com/Yetanxin/erp/internal/platform/config"
	"github.com/Yetanxin/erp/internal/domain/finance"
	"github.com/Yetanxin/erp/internal/domain/inventory"
	"github.com/Yetanxin/erp/internal/domain/product"
	"github.com/Yetanxin/erp/internal/domain/purchase"
	"github.com/Yetanxin/erp/internal/platform/setpool"
	"github.com/Yetanxin/erp/internal/platform/store"
	"github.com/Yetanxin/erp/internal/domain/supplier"
	"github.com/Yetanxin/erp/internal/platform/web"
)

// main 的执行顺序就是服务的"启动依赖链"：
// 读配置 → 连数据库 → 加载模板 → 组装模块 → 注册路由 → 监听端口。
// 任何一步失败都直接退出，绝不带着半残状态继续跑（fail fast）。
func main() {
	// 1) 读配置。失败时 log.Fatalf 打印原因并以非 0 状态码退出，
	// 这样 systemd / 容器编排能看到"启动失败"，而不是一个看似健康实则缺配置的进程。
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2) 连数据库。context.Background() 作为所有请求 context 的根。
	ctx := context.Background()
	db, err := store.Open(ctx, cfg.DSN)
	if err != nil {
		// 只打印错误本身，绝不打印 cfg.DSN：里面有明文密码，日志文件本身就是泄露点。
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer db.Close()

	// 默认账套库名（来自 DB_DSN）。未配置 SYS_DSN 时登录页只有这一个账套。
	defaultDB := ""
	if dsnCfg, perr := mysql.ParseDSN(cfg.DSN); perr == nil {
		defaultDB = dsnCfg.DBName
	}

	// 2.5) 系统库（可选）：登录页的账套下拉、账套合法性校验都靠它。
	var sysDB *sql.DB
	if cfg.SysDSN != "" {
		sysDB, err = store.Open(ctx, cfg.SysDSN)
		if err != nil {
			log.Fatalf("初始化系统库失败: %v", err)
		}
		defer sysDB.Close()
	}

	// 账套连接池：按会话里的账套库名取连接（同时打开的账套上限 8 个）。
	dsnTemplate := cfg.SysDSN
	if dsnTemplate == "" {
		dsnTemplate = cfg.DSN
	}
	pool := setpool.New(dsnTemplate, 8)
	defer pool.Close()

	// 3) 加载模板。放在启动阶段而不是每次请求解析，原因有两个：
	//    一是避免重复解析开销，二是模板写错时进程起不来，问题暴露在部署时而不是用户点击时。
	//    登录页在未登录时显示不了当前账套，用默认库名兜底。
	renderer, err := web.NewRenderer(defaultDB)
	if err != nil {
		log.Fatalf("初始化模板失败: %v", err)
	}

	staticFS, err := web.StaticFS()
	if err != nil {
		log.Fatalf("初始化静态资源失败: %v", err)
	}

	// 4) 组装业务模块：repo（SQL）→ handler（HTTP）。
	// 依赖逐层手写传入（依赖注入），不使用全局变量，
	// 这样谁依赖谁一目了然，将来写测试也能换成假实现。
	// 各业务 repo 不再持有固定连接：请求进来后由中间件按会话里的账套把库放进 context，
	// repo 通过 web.DBFromContext 取当前账套的连接。
	productRepo := product.NewRepo(web.DBFromContext)
	productService := product.NewService(productRepo)
	productHandler := product.NewHandler(productService, renderer)

	supplierRepo := supplier.NewRepo(web.DBFromContext)
	supplierService := supplier.NewService(supplierRepo)
	supplierHandler := supplier.NewHandler(supplierService, renderer)

	purchaseRepo := purchase.NewRepo(web.DBFromContext)
	purchaseService := purchase.NewService(purchaseRepo)
	purchaseHandler := purchase.NewHandler(purchaseService, renderer)

	// 库存当前只有查询，没有业务规则，所以不设 service 层，handler 直接依赖 repo。
	inventoryRepo := inventory.NewRepo(web.DBFromContext)
	inventoryHandler := inventory.NewHandler(inventoryRepo, renderer)

	// 财务：应付查询 + 付款登记。核销下一轮加入。
	financeRepo := finance.NewRepo(web.DBFromContext)
	financeService := finance.NewService(financeRepo)
	financeHandler := finance.NewHandler(financeService, renderer)

	// 认证：登录、会话校验。中间件负责拦截未登录请求，并按会话里的账套挂载连接。
	authService := auth.NewService(sysDB, pool, defaultDB)
	authHandler := auth.NewHandler(authService, renderer)
	authMW := auth.NewMiddleware(authService)

	// 5) 注册路由。所有路由集中在这一处，
	// 以后加鉴权/日志中间件只需在这里包一层，不必去改每个 handler。
	mux := http.NewServeMux()

	// ---- 公开路由：不需要登录 ----
	//
	// "GET /healthz" 是 Go 1.22 起支持的方法+路径模式：
	// POST /healthz 会被标准库自动判为 405，不需要在 handler 里手写方法校验。
	// 健康检查必须公开：监控系统不会带 Cookie。
	mux.HandleFunc("GET /healthz", handleHealth(db))

	// 登录页与登录/登出接口必须公开，否则会形成"要登录才能访问登录页"的死循环。
	mux.HandleFunc("GET /login", authHandler.LoginForm)
	mux.HandleFunc("POST /login", authHandler.Login)
	mux.HandleFunc("POST /logout", authHandler.Logout)

	// 静态资源公开：登录页本身也要加载 CSS。
	// 静态资源没有敏感数据，包在认证后面只会让登录页变成白板。
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))

	// ---- 受保护路由：必须登录 ----
	//
	// protected 把"是否需要登录"这件事集中表达在路由注册处，
	// 而不是散落在每个 handler 开头。新增路由时忘记加保护的风险也因此可见：
	// 只要它出现在这一组里，就一定带中间件。
	protected := func(h http.HandlerFunc) http.Handler {
		return authMW.RequireLogin(h)
	}

	// perm = 登录 + 功能点校验。
	// 两个中间件的顺序是固定的：先认证（知道"你是谁"），再授权（判断"你能做什么"）。
	// 权限码与 db/migrations/set/0009 里的 permissions.code 一一对应。
	perm := func(code string, h http.HandlerFunc) http.Handler {
		return authMW.RequireLogin(authMW.RequirePerm(code)(h))
	}

	// 路由按"方法 + 路径"精确匹配。GET /products/new 比 GET /products 更长、更具体，
	// ServeMux 会自动选择更精确的那条，不需要关心注册顺序。
	mux.Handle("GET /products", perm("basic.product", productHandler.List))
	mux.Handle("GET /products/new", perm("basic.product", productHandler.NewForm))
	mux.Handle("POST /products", perm("basic.product", productHandler.Create))

	mux.Handle("GET /suppliers", perm("basic.supplier", supplierHandler.List))
	mux.Handle("GET /suppliers/new", perm("basic.supplier", supplierHandler.NewForm))
	mux.Handle("POST /suppliers", perm("basic.supplier", supplierHandler.Create))

	// {id} 是 Go 1.22 的路径参数写法，handler 里用 r.PathValue("id") 取值。
	mux.Handle("GET /purchase-orders", perm("supply.purchase_order", purchaseHandler.List))
	mux.Handle("GET /purchase-orders/new", perm("supply.purchase_order", purchaseHandler.NewForm))
	mux.Handle("POST /purchase-orders", perm("supply.purchase_order", purchaseHandler.Create))
	mux.Handle("GET /purchase-orders/{id}", perm("supply.purchase_order", purchaseHandler.Detail))
	// 审核/入库属于"入库"权限，与"能建单"分开：可以建单但不能入库是真实岗位配置。
	mux.Handle("POST /purchase-orders/{id}/approve", perm("supply.receipt", purchaseHandler.Approve))
	mux.Handle("POST /purchase-orders/{id}/receive", perm("supply.receipt", purchaseHandler.Receive))

	mux.Handle("GET /inventory", perm("supply.inventory", inventoryHandler.List))

	mux.Handle("GET /payables", perm("finance.payable", financeHandler.ListPayables))
	mux.Handle("GET /payments", perm("finance.payment", financeHandler.ListPayments))
	mux.Handle("GET /payments/new", perm("finance.payment", financeHandler.NewPaymentForm))
	mux.Handle("POST /payments", perm("finance.payment", financeHandler.CreatePayment))
	mux.Handle("GET /payments/{id}/write-off", perm("finance.write_off", financeHandler.WriteOffForm))
	mux.Handle("POST /payments/{id}/write-off", perm("finance.write_off", financeHandler.CreateWriteOff))

	// "{$}" 表示"只匹配根路径 /"，不会像旧写法 "/" 那样兜住所有未匹配路径。
	// 首页也受保护：未登录访问 / 会先被送到登录页，而不是先跳到商品页再被踢回来。
	mux.Handle("GET /{$}", protected(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/products", http.StatusFound)
	}))

	// 6) 构造 http.Server 并监听。
	// 不直接用 http.ListenAndServe(addr, mux)，因为那样无法设置下面的超时。
	srv := &http.Server{
		Addr:    cfg.Addr,
		Handler: mux,

		// ReadHeaderTimeout 限制"读请求头"的最长时间。
		// 不设它有真实风险：攻击者以极慢速率发送请求头（Slowloris），
		// 每条连接都能被拖住很久，少量连接即可耗尽服务端连接资源。
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("erp server listening on %s", cfg.Addr)

	// ListenAndServe 只在出错时返回（正常运行时永远阻塞）。
	// http.ErrServerClosed 是"被主动关闭"的预期错误（调用 Shutdown 时产生），不算失败。
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("服务异常退出: %v", err)
	}
}

// handleHealth 返回健康检查 handler。
//
// 为什么健康检查要连带检查数据库？
// "进程活着"和"服务可用"是两件事。数据库断了页面全打不开，但进程仍在跑；
// 这时若探活返回 200，负载均衡/监控会认为一切正常，故障就被藏起来了。
//
// 用"返回 handler 的函数"（闭包）而不是在 handler 里访问包级全局 db，
// 是为了让依赖作为参数显式传入：依赖可见、可测试、不引入共享可变状态。
func handleHealth(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 用 r.Context() 而非 context.Background()：客户端断开时查询会立即取消。
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")

		if err := db.PingContext(ctx); err != nil {
			// 具体错误（库名、账号、网络）只写服务端日志，不回显给客户端。
			log.Printf("healthz: 数据库探活失败: %v", err)
			// WriteHeader 必须在 Write 之前：第一次 Write 会自动补发 200，
			// 之后再调 WriteHeader 只会打印 superfluous 警告，状态码已经改不了了。
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "db: unavailable\n")
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok\n")
	}
}
