// 系统管理端入口（8081）：平台级功能，只连系统库 erp_sys。
//
// 与 cmd/server（业务端 8080）的关系：
//   - 同一份代码库、同一个 MySQL 实例，但不同的库、不同的端口、不同的账号体系；
//   - 两个进程不互相调用（不是微服务），管理面改配置/建账套不需要停业务。
//
// 装配顺序与业务端一致：读配置 → 连库 → 加载模板 → 组装 → 注册路由 → 监听。
package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"time"

	"github.com/Yetanxin/erp/internal/admin/provision"
	"github.com/Yetanxin/erp/internal/admin/setusers"
	"github.com/Yetanxin/erp/internal/admin/sysadmin"
	"github.com/Yetanxin/erp/internal/platform/config"
	"github.com/Yetanxin/erp/internal/platform/store"
	"github.com/Yetanxin/erp/internal/platform/web"
)

func main() {
	cfg, err := config.LoadAdmin()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	ctx := context.Background()
	db, err := store.Open(ctx, cfg.SysDSN)
	if err != nil {
		log.Fatalf("初始化系统库失败: %v", err)
	}
	defer db.Close()

	renderer, err := web.NewAdminRenderer()
	if err != nil {
		log.Fatalf("初始化管理端模板失败: %v", err)
	}

	staticFS, err := web.StaticFS()
	if err != nil {
		log.Fatalf("初始化静态资源失败: %v", err)
	}

	repo := sysadmin.NewRepo(db)
	// 建账套需要"建库 + 跑迁移 + 初始化账号"，由 provision 包负责；
	// 它用系统库 DSN 作模板，按账套库名生成新 DSN。
	prov := provision.New(cfg.SysDSN)
	service := sysadmin.NewService(repo, prov)
	handler := sysadmin.NewHandler(service, renderer)
	mw := sysadmin.NewMiddleware(service)
	// 账套内用户/角色维护：连的是各账套库，所以单独一个 handler。
	usersHandler := setusers.NewHandler(repo, prov, renderer)

	mux := http.NewServeMux()

	// 公开：健康检查、登录、静态资源
	mux.HandleFunc("GET /healthz", adminHealth(db))
	mux.HandleFunc("GET /login", handler.LoginForm)
	mux.HandleFunc("POST /login", handler.Login)
	mux.HandleFunc("POST /logout", handler.Logout)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))

	// 受保护：账套管理
	protected := func(h http.HandlerFunc) http.Handler { return mw.RequireAdmin(h) }
	mux.Handle("GET /sets", protected(handler.ListSets))
	mux.Handle("GET /sets/new", protected(handler.NewSetForm))
	mux.Handle("POST /sets", protected(handler.CreateSet))

	// 账套内操作员与角色
	mux.Handle("GET /sets/{id}/users", protected(usersHandler.List))
	mux.Handle("GET /sets/{id}/users/new", protected(usersHandler.NewUserForm))
	mux.Handle("POST /sets/{id}/users", protected(usersHandler.Create))
	mux.Handle("POST /sets/{id}/users/{uid}/role", protected(usersHandler.SaveRole))
	mux.Handle("POST /sets/{id}/users/{uid}/password", protected(usersHandler.ResetPassword))

	// 账套内角色与角色权限（角色是权限的唯一载体）
	mux.Handle("GET /sets/{id}/roles", protected(usersHandler.Roles))
	mux.Handle("POST /sets/{id}/roles", protected(usersHandler.CreateRole))
	mux.Handle("POST /sets/{id}/roles/{rid}/perms", protected(usersHandler.SaveRolePerms))
	mux.Handle("GET /{$}", protected(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/sets", http.StatusFound)
	}))

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("ERP admin server listening on %s", cfg.Addr)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}

// adminHealth 探活：系统库不可用时返回 503，具体原因只写日志。
func adminHealth(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := db.PingContext(ctx); err != nil {
			log.Printf("sysadmin: 健康检查失败: %v", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("db: unavailable"))
			return
		}
		_, _ = w.Write([]byte("ok"))
	}
}
