# 中小企业进销存 ERP（Go + MySQL）

面向小型贸易企业的进销存核心业务系统，V1.0 目标打通：采购 → 入库 → 库存 → 销售 → 出库 → 应收应付 → 收付款 → 核销。

技术栈固定：Go 标准库（`net/http` + `html/template`）、MySQL、原生 SQL（`database/sql`）、Linux 部署。
不使用：微服务、Redis、消息队列、ORM、前端框架。

## 当前进度

第 12 步（**V0.5 业务闭环已完成**）：商品 → 供应商 → 采购订单 → 审核 → 入库（库存余额+流水）→ 应付自动生成 → 付款登记 → 核销（应付结清），全流程在登录后操作。

下一步：核销撤销、权限（角色），以及投递前的收尾（Linux 部署、演示数据、文档）。

## 登录

演示账号：`admin` / `admin123`（见 `seeds/admin_user.sql`；正式部署必须修改）。

除健康检查、登录页、静态资源外，所有页面与接口都要求登录；未登录访问会被 303 送到 `/login`。

已实现路由：

| 路由 | 说明 |
|---|---|
| `GET /healthz` | 健康检查（含数据库探活，异常返回 503；无需登录） |
| `GET /login` | 登录页（无需登录） |
| `POST /login` | 提交登录（成功 303 + 下发会话 Cookie；失败 401） |
| `POST /logout` | 退出登录（删除服务端会话） |
| `GET /products` | 商品列表页 |
| `GET /products/new` | 新增商品表单 |
| `POST /products` | 提交新增（成功 303 跳转列表；校验失败 400；编码重复 409） |
| `GET /suppliers` | 供应商列表页 |
| `GET /suppliers/new` | 新增供应商表单 |
| `POST /suppliers` | 提交新增（状态码语义同商品） |
| `GET /purchase-orders` | 采购订单列表 |
| `GET /purchase-orders/new` | 新建采购订单（固定 5 行明细） |
| `POST /purchase-orders` | 建单，成功 303 跳转详情 |
| `GET /purchase-orders/{id}` | 采购订单详情 |
| `POST /purchase-orders/{id}/approve` | 审核（草稿 → 已审核） |
| `POST /purchase-orders/{id}/receive` | 确认入库（已审核 → 已完成，同时写库存） |
| `GET /inventory` | 库存查询（余额 + 流水，只读） |
| `GET /payables` | 应付账款列表（入库时自动生成，只读） |
| `GET /payments` | 付款单列表 |
| `GET /payments/new` | 登记付款表单 |
| `POST /payments` | 提交付款（校验金额不超过未结应付） |
| `GET /payments/{id}/write-off` | 核销页（列出该供应商未结应付） |
| `POST /payments/{id}/write-off` | 提交核销（写分配明细并回填两侧金额） |
| `GET /` | 302 跳转到 `/products` |
| `GET /static/` | 静态资源（CSS） |

## 环境要求

- Go 1.26+（`go.mod` 声明 `go 1.26.0`，由 `golang.org/x/crypto` 的要求决定；本机装 1.24.1，靠 `GOTOOLCHAIN=auto` 自动下载工具链）
- MySQL 5.7+（本机：Windows 服务 `MySQL57`，127.0.0.1:3306，5.7.43）

## 依赖

| 依赖 | 用途 | 为什么必须引入 |
|---|---|---|
| `github.com/go-sql-driver/mysql` | MySQL 驱动 | 标准库不含任何数据库驱动，只能引第三方 |
| `golang.org/x/crypto` | bcrypt 密码哈希 | 标准库没有 bcrypt；自己实现慢哈希容易出错（成本参数、盐、恒定时间比较） |

除此之外暂无其他第三方依赖。

## 配置

配置来源优先级：**真实环境变量 > `.env` 文件**。

```powershell
Copy-Item .env.example .env   # 然后填写真实值；.env 已被 git 忽略
```

| 变量 | 说明 |
|---|---|
| `PORT` | HTTP 监听端口，缺省 `8080` |
| `DB_DSN` | 必填。形如 `用户:密码@tcp(127.0.0.1:3306)/erp?charset=utf8mb4&parseTime=true&loc=Local` |

DSN 参数说明：

- `charset=utf8mb4` —— MySQL 5.7 服务端默认是 latin1，不显式指定会写入乱码；
- `parseTime=true` —— 让 `DATETIME`/`TIMESTAMP` 扫描成 `time.Time` 而不是 `[]byte`；
- `loc=Local` —— 时间解析使用本机时区，避免时区错位。

## 数据库初始化

用管理员账号执行一次：

```sql
CREATE DATABASE IF NOT EXISTS erp DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;
CREATE USER 'erp_a'@'localhost' IDENTIFIED BY '你的密码';
GRANT ALL PRIVILEGES ON erp.* TO 'erp_a'@'localhost';
FLUSH PRIVILEGES;
```

注意：只执行 `CREATE USER` 不够，必须 `GRANT` 授权，否则启动时报 `Error 1044 Access denied`。

## 数据库迁移

迁移脚本放在 `migrations/`，命名 `NNNN_描述.sql`，**按编号顺序执行，已执行过的文件不允许修改**（要变就新增下一个编号）。

当前已执行：

- `0001_init.sql` —— 建 `products` 表
- `0002_create_suppliers.sql` —— 建 `suppliers` 表
- `0003_create_purchase_orders.sql` —— 建 `doc_no_seq`、`purchase_orders`、`purchase_order_items`
- `0004_create_receipts_and_inventory.sql` —— 建 `warehouses`（含默认仓库）、`inventory_balances`、`inventory_movements`、`purchase_receipts`、`purchase_receipt_items`
- `0005_create_accounts_payable.sql` —— 建 `accounts_payable`（采购入库时自动生成）
- `0006_create_users_and_sessions.sql` —— 建 `users`、`sessions`（服务端会话）
- `0007_create_payments.sql` —— 建 `payments`（付款单，核销余额字段已预留）
- `0008_create_write_off_details.sql` —— 建 `write_off_details`（付款 ↔ 应付的分配明细）

执行方式（PowerShell）：

```powershell
$env:MYSQL_PWD='你的密码'
$OutputEncoding = New-Object System.Text.UTF8Encoding $false
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
Get-Content -Raw -Encoding UTF8 'migrations\0001_init.sql' | mysql --default-character-set=utf8mb4 -h 127.0.0.1 -P 3306 -u erp_a erp
```

三个要点，缺一个就会出问题：

- `--default-character-set=utf8mb4`：告诉客户端"我发的是 UTF-8 字节"，否则按 latin1 解析，中文注释和数据都会乱码；
- `$OutputEncoding` 设成 UTF-8：PowerShell 5.1 默认按系统 ANSI（GBK）把字符串喂给原生命令，设错就变成乱码；
- **不能**用 `mysql ... < file`：`<` 是 cmd 的重定向语法，PowerShell 不支持。

## 演示数据（可选）

`seeds/` 与 `migrations/` 是两类东西，不要混：

- `migrations/` 是**结构**，每个环境都必须执行，且只能追加；
- `seeds/` 是**数据**，只有本地开发/演示需要，生产环境不执行。

```powershell
$env:MYSQL_PWD='你的密码'
$OutputEncoding = New-Object System.Text.UTF8Encoding $false
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
Get-Content -Raw -Encoding UTF8 'seeds\demo_products.sql' | mysql --default-character-set=utf8mb4 -h 127.0.0.1 -P 3306 -u erp_a erp
```

可用脚本：`seeds/admin_user.sql`（管理员账号）、`seeds/demo_products.sql`（5 条商品）、`seeds/demo_suppliers.sql`（3 条供应商）。
两者都可重复执行（靠唯一索引 + `ON DUPLICATE KEY UPDATE` 保证幂等）。

## 运行

```powershell
go build -o bin/erp-server.exe ./cmd/server
.\bin\erp-server.exe
```

浏览器打开 <http://127.0.0.1:8080/products>。

## 一键启动（推荐）

### Windows：**双击**（不用开命令行）

| 文件 | 作用 |
|---|---|
| `scripts\start-win.cmd` | **双击即可**：首次自动编译 → 启动服务（独立最小化窗口）→ 等 `/healthz` 就绪 → 打开登录页 |
| `scripts\stop-win.cmd` | **双击即可**：停止服务 |

- 服务跑在独立的 "ERP Server" 窗口里（最小化），窗口用 `Ctrl+F5` 刷新浏览器不影响；**关掉那个窗口即停止服务**。
- 没就绪时脚本会自己报错并提示看哪个窗口，不会一闪而过。

> `.ps1` **不要直接双击**：Windows 默认用记事本打开它，或窗口一闪就关（执行策略）。需要命令行用法时才用：
> ```powershell
> powershell -ExecutionPolicy Bypass -File .\scripts\start-win.ps1 -NoBrowser
> powershell -ExecutionPolicy Bypass -File .\scripts\start-win.ps1 -Stop
> ```

### Linux（systemd 部署机）

```bash
sudo ./scripts/start-linux.sh            # 启动
sudo ./scripts/start-linux.sh --restart  # 重启
./scripts/start-linux.sh --status        # 只查状态
sudo ./scripts/start-linux.sh --stop     # 停止
```

两个平台共同点：**启动成功后必须 `/healthz` 返回 ok**，避免"进程起来了但数据库连不上"的假成功。

## 验证

```powershell
Invoke-WebRequest http://127.0.0.1:8080/healthz -UseBasicParsing
```

- 数据库可用 → `200`，响应体 `ok`
- 数据库不可用 → `503`，响应体 `db: unavailable`，具体原因只写服务端日志
- 启动时数据库连不上 → 进程直接退出（fail fast），不会带着坏配置运行

## Linux 交叉编译

```powershell
$env:GOOS='linux'; $env:GOARCH='amd64'
go build -o bin/erp-server-linux-amd64 ./cmd/server
$env:GOOS=''; $env:GOARCH=''
```

产物为 ELF 可执行文件（模板与 CSS 已编入其中，服务器上不需要额外文件）。

## 部署（Linux / Rocky 9）

**已在 Rocky Linux 9.9 + MySQL 8.0.46 实机验证通过**：交叉编译 → 上传 → 建库导表 → systemd 托管 → SELinux/firewalld → 完整业务闭环（登录→建单→审核→入库→应付→付款→核销）。服务常驻内存约 13 MB。

完整步骤见 **[deploy/README.md](deploy/README.md)**，要点：

| 内容 | 位置 |
|---|---|
| systemd 单元 | `deploy/erp.service`（`EnvironmentFile=/etc/erp/erp.env`，日志走 journald） |
| 建库与账号 | `deploy/bootstrap.sql` |
| 二进制安装位置 | `/usr/local/bin/erp-server`（SELinux 标签 `bin_t`，放 `/opt` 下通常起不来） |
| 防火墙 | 需放行 8080/tcp |

## 目录约定

```
cmd/server/         进程入口，只做装配：读配置 -> 连库 -> 加载模板 -> 组装模块 -> 注册路由 -> 监听
internal/config/    配置读取（环境变量 + 极简 .env 解析）
internal/store/     数据库连接池（不认识业务表）
internal/web/       HTTP 公共层：模板渲染、embed 静态资源
internal/product/   商品业务域：handler（HTTP）-> service（规则）-> repo（SQL）
internal/supplier/  供应商业务域，结构与 product 一致
internal/purchase/  采购订单（含事务建单、单号生成、明细快照、入库写库存）
internal/inventory/ 库存查询（余额 + 流水，只读，无 service 层）
internal/finance/   财务域（当前只有应付列表；付款与核销待加入）
internal/auth/      认证：bcrypt 校验、服务端会话、登录中间件
internal/docno/     单号生成（PO/PR/AP/PY 共用一套规则）
internal/web/       公共 HTTP 层（模板、静态资源、当前用户 context）
internal/form/      表单字段错误的通用载体（多模块共用）
internal/decimal/   十进制字符串格式校验（与数据库 DECIMAL 定义同步）
internal/<模块>/    后续模块同此结构（purchase、inventory、finance …）
scripts/            启停脚本（Windows / Linux）
deploy/             部署产物：systemd 单元、建库脚本、部署手册
migrations/         结构变更脚本，按编号手动执行，只能追加
seeds/              演示数据脚本，可选执行
docs/               学习日志等文档
```

## 开发约定

- 一次只实现一个小用例，做完即验证、即提交。
- 过账类动作必须在同一事务内完成：库存余额 + 库存流水 + 单据状态 + 应收应付。
- 金额与数量使用 `DECIMAL`，金额由后端计算，不接受客户端提交的值。
- 权限校验必须在后端完成，不信任客户端传来的身份。
- 数据库字符集统一 `utf8mb4`（MySQL 5.7 默认 latin1，必须显式指定）。
- 日志中不打印 DSN（含密码），也不把数据库内部错误回显给客户端。
