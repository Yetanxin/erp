# 中小企业进销存 ERP（Go + MySQL）

面向小型贸易企业的进销存核心业务系统，V1.0 目标打通：采购 → 入库 → 库存 → 销售 → 出库 → 应收应付 → 收付款 → 核销。

技术栈固定：Go 标准库（`net/http` + `html/template`）、MySQL、原生 SQL（`database/sql`）、Linux 部署。
不使用：微服务、Redis、消息队列、ORM、前端框架。

## 当前进度

第 15 步：业务闭环已完成（商品 → 供应商 → 采购 → 审核 → 入库 → 库存 → 应付 → 付款 → 核销），
系统管理端（8081）可完整创建账套：**建库 → 执行账套库迁移 → 创建操作员并赋「账套主管」角色 → 登记**，已实机验证（19 张表、角色权限正确、空账套可登录）。

权限闭环已打通：系统管理员建账套 → 账套内分配角色 → 操作员登录后只能看到/访问被授权的模块（后端 403 拦截，菜单同步隐藏）。

下一步：核销撤销、操作日志、备份恢复演练。

## 两个服务（同一代码库，同一个 MySQL）

| 服务 | 端口 | 连的库 | 登录身份 | 职责 |
|---|---|---|---|---|
| 业务端 `cmd/server` | 8080 | 账套库（如 `erp`） | **操作员**（账套内 `users`） | 商品/供应商/采购/库存/财务 |
| 系统管理 `cmd/admin` | 8081 | 系统库 `erp_sys` | **系统管理员**（`sys_admin`） | 建账套、平台配置、后续的用户/角色分配 |

> 这不是微服务：两个进程不互相调用，只是共享同一份代码与同一个 MySQL 实例。
> 拆开的理由是管理面（建账套/改权限）不该要求停业务，且账号体系物理隔离能防止"系统管理员顺手看客户单据"。

## 账套与切换

一个账套 = 一个独立业务库（`erp`、`erp_setdemo` …），数据物理隔离。新建账套时自动完成：

1. `CREATE DATABASE`（utf8mb4）
2. 执行 `db/migrations/set/*.sql`（19 张表）
3. 创建操作员 `admin / admin123` 并赋予内置角色「账套主管」
4. 写入 `erp_sys.account_sets` 登记

### 建账套需要的数据库授权

新建账套会执行 `CREATE DATABASE erp_<编码>`，所以应用账号要能操作整个 **`erp_%` 前缀**的库：

```sql
GRANT ALL PRIVILEGES ON `erp\_%`.* TO 'erp_a'@'localhost';
FLUSH PRIVILEGES;
```

> 只授 `erp\_set%` 时，账套编码必须以 `set` 开头（如 `set02`）才能建成功；
> 用其它编码（如 `testrun` → 库名 `erp_testrun`）会失败，服务端日志会出现
> `Error 1044 Access denied ... to database 'erp_testrun'`。这是最常见的"建账套失败"原因。

### 已有老库接入（手工建过库、没走"新建账套"的）

手工建的账套库会缺三样，必须补齐，否则表现为"登录后没有任何菜单 / 全 403 / 管理端看不到这个账套"：

1. **系统库登记**（否则管理端账套列表里没有它）；
2. **账套库迁移全量执行**（尤其 `0009`，否则连 `roles` / `permissions` 表都没有）；
3. **给管理员赋 `manager` 角色**（否则登录成功但权限集为空）。

```sql
-- ① 系统库
INSERT INTO account_sets (code, name, db_name, remark, status)
VALUES ('set01', '默认账套', 'erp', '手工建的老库补充登记', 1);

-- ② 账套库
INSERT INTO user_roles (user_id, role_id)
SELECT u.id, r.id FROM users u JOIN roles r ON r.code = 'manager' WHERE u.username = 'admin';
```

权限是每次请求现查的，**不需要重启服务**，刷新页面即生效。

**登录时选择账套**（业务端读 `SYS_DSN` 列出启用账套）：

- 登录页有账套下拉（`默认账套 erp`、`演示账套A erp_setdemo`…），选哪个就登进哪个账套库；
- 会话 Cookie 的值是 `<账套库名>.<令牌>`：中间件先按库名取连接，再在该库校验令牌；
- 改 Cookie 里的账套名无法越权（令牌在别的库里校验不过，实测返回 303 回登录页）；
- 登录页默认选中的账套顺序：**上次成功登录的账套**（cookie `erp_last_set`，30 天）→ `DB_DSN` 指向的默认账套 → 列表第一个；
- 未配置 `SYS_DSN` 时退化为单账套（只有 `DB_DSN` 指向的那个，选择框只有一项）；
- 顶部始终显示当前账套；**切换账套 = 退出后重新登录**（会话绑定账套，不做跨账套共用会话）。

**重置密码会让该用户的旧会话立即失效**（同一事务里删除其 `sessions` 行），实测重置后旧 Cookie 访问 → 303 踢回登录页。

```ini
# 原账套
DB_DSN=erp_a:密码@tcp(127.0.0.1:3306)/erp?charset=utf8mb4&parseTime=true&loc=Local
# 切到新账套（全新空数据）
DB_DSN=erp_a:密码@tcp(127.0.0.1:3306)/erp_setdemo?charset=utf8mb4&parseTime=true&loc=Local
```

## 登录

| 入口 | 账号 | 说明 |
|---|---|---|
| 业务端 <http://127.0.0.1:8080/> | `admin` / `admin123` | 账套内操作员（`seeds/admin_user.sql`） |
| 系统管理 <http://127.0.0.1:8081/> | `sysadmin` / `sys123456` | 系统管理员（`seeds/sys_admin.sql`） |

两者都是演示账号，正式部署必须修改。除健康检查、登录页、静态资源外，所有页面与接口都要求登录。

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

系统管理端（8081）路由：

| 路由 | 说明 |
|---|---|
| `GET /healthz` | 系统库探活（无需登录） |
| `GET /login` / `POST /login` | 管理员登录（`sysadmin`） |
| `POST /logout` | 退出 |
| `GET /sets` | 账套列表 |
| `GET /sets/new` / `POST /sets` | 新建账套（自动建库 + 迁移 + 建操作员） |
| `GET /sets/{id}/users` | 账套内**操作员与权限**（左列表点选 → 右侧详情） |
| `GET /sets/{id}/users/new` | 新建操作员（独立页） |
| `POST /sets/{id}/users` | 提交新建 |
| `POST /sets/{id}/users/{uid}/role` | 设置角色（**一人一角色**，单选；`role_id=0` 表示不分配） |
| `POST /sets/{id}/users/{uid}/password` | 重置密码 |
| `GET /sets/{id}/roles` | 角色列表 + 权限勾选编辑 |
| `POST /sets/{id}/roles` | 新建角色 |
| `POST /sets/{id}/roles/{rid}/perms` | 保存角色权限（整体替换）|
| `GET /` | 302 跳转到 `/sets` |

## 管理端导航与账套提示

- 侧栏分两级：**平台 → 账套管理**；**账套 · <名称> → 操作员与权限 / 角色与权限**（进入哪个账套的页面，侧栏就显示该账套的二级入口，cookie `erp_admin_set` 记住最近账套，仅影响导航不参与授权）。
- **账号按账套隔离**：在管理端重置的是哪个账套的密码，业务端登录就必须选同一个账套。
  因此登录失败提示会带上所选的账套名，例如 `用户名或密码错误（账套：erp）`；
  重置密码按钮下方也注明了"只对账套「X」的该操作员生效"。
- 重置密码要求至少 6 位，不足会被拒绝并在页面顶部提示（不会静默失败）。

## 权限模型（RBAC）

```
用户 ──(user_roles)── 角色 ──(role_permissions)── 功能点
```

- **一人一角色**（单选），用户不单独授权：任何权限都能追溯到唯一来源；
- **防呆**：不允许把最后一个账套主管降级为别的角色（否则此账套再无人能管理），服务端拦截并提示；
- 内置角色：`manager 账套主管`（8 项全选）、`operator 普通用户`（默认空），内置角色不可删除；
- **角色可自建、权限可随时改**：管理端「账套 → 角色」里勾选功能点，保存后属于该角色的操作员立即生效（无需重新登录）。实测：新建 `finance_clerk 财务专员`（只勾财务三项）→ 该角色用户菜单只剩「应付账款 / 付款单」，访问 `/products`、`/purchase-orders`、`/inventory` 均 403；
- 功能点 8 个，分组显示：基本信息（商品/供应商）、供应链（采购订单/入库/库存）、财务（应付/付款/核销）；
- **菜单按权限隐藏只是体验，真正的边界是后端中间件**：`perm("finance.payment", h)`，无权限返回 403；
- 权限每次请求现查（一条小 JOIN），改角色后立即生效，无需重新登录。

实测：`operator` 用户登录后访问 `/products`、`/payments` 均返回 403；`manager` 导航显示 6 项、页面 200。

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
| `DB_DSN` | 必填。业务端默认账套库，形如 `用户:密码@tcp(127.0.0.1:3306)/erp?charset=utf8mb4&parseTime=true&loc=Local` |
| `SYS_DSN` | 可选。系统库（`erp_sys`）；业务端配置它之后登录页才能列出并选择多个账套 |
| `ADMIN_PORT` | 可选。系统管理端端口，缺省 `8081` |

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

两套迁移，作用范围不同：

- **账套库**：`db/migrations/set/`，每个账套库（`erp`、`erp_set02` …）都要执行；
- **系统库**：`db/migrations/sys/`，全平台只执行一次。

命名 `NNNN_描述.sql`，**按编号顺序执行，已执行过的文件不允许修改**（要变就新增下一个编号）。

账套库当前已执行：

- `0001_init.sql` —— 建 `products` 表
- `0002_create_suppliers.sql` —— 建 `suppliers` 表
- `0003_create_purchase_orders.sql` —— 建 `doc_no_seq`、`purchase_orders`、`purchase_order_items`
- `0004_create_receipts_and_inventory.sql` —— 建 `warehouses`（含默认仓库）、`inventory_balances`、`inventory_movements`、`purchase_receipts`、`purchase_receipt_items`
- `0005_create_accounts_payable.sql` —— 建 `accounts_payable`（采购入库时自动生成）
- `0006_create_users_and_sessions.sql` —— 建 `users`、`sessions`（操作员账号与服务端会话）
- `0007_create_payments.sql` —— 建 `payments`（付款单，核销余额字段已预留）
- `0008_create_write_off_details.sql` —— 建 `write_off_details`（付款 ↔ 应付的分配明细）
- `0009_create_roles_permissions.sql` —— 建 `roles`、`permissions`、`role_permissions`、`user_roles`（RBAC 框架 + 8 个功能点 + 2 个内置角色）

系统库当前已执行：

- `0001_init_sys.sql` —— 建 `sys_admin`、`account_sets`、`sys_sessions`

执行方式（PowerShell，以账套库为例）：

```powershell
$env:MYSQL_PWD='你的密码'
$OutputEncoding = New-Object System.Text.UTF8Encoding $false
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
Get-Content -Raw -Encoding UTF8 'db\migrations\set\0001_init.sql' | mysql --default-character-set=utf8mb4 -h 127.0.0.1 -P 3306 -u erp_a erp
```

三个要点，缺一个就会出问题：

- `--default-character-set=utf8mb4`：告诉客户端"我发的是 UTF-8 字节"，否则按 latin1 解析，中文注释和数据都会乱码；
- `$OutputEncoding` 设成 UTF-8：PowerShell 5.1 默认按系统 ANSI（GBK）把字符串喂给原生命令，设错就变成乱码；
- **不能**用 `mysql ... < file`：`<` 是 cmd 的重定向语法，PowerShell 不支持。

## 演示数据（可选）

`db/seeds/` 与 `db/migrations/` 是两类东西，不要混：

- `db/migrations/` 是**结构**，每个环境都必须执行，且只能追加；
- `db/seeds/` 是**数据**，只有本地开发/演示需要，生产环境不执行。`set/` 给账套库，`sys/` 给系统库。

```powershell
$env:MYSQL_PWD='你的密码'
$OutputEncoding = New-Object System.Text.UTF8Encoding $false
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
Get-Content -Raw -Encoding UTF8 'db\seeds\set\demo_products.sql' | mysql --default-character-set=utf8mb4 -h 127.0.0.1 -P 3306 -u erp_a erp
```

可用脚本（账套库）：`db/seeds/set/admin_user.sql`（操作员账号 `admin`）、`db/seeds/set/demo_products.sql`（5 条商品）、`db/seeds/set/demo_suppliers.sql`（3 条供应商）。
可用脚本（系统库）：`db/seeds/sys/sys_admin.sql`（系统管理员 `sysadmin`）。
都可重复执行（靠唯一索引 + `ON DUPLICATE KEY UPDATE` 保证幂等）。

### 重置为「从 0 开始」（演示/验收前用）

```powershell
Get-Content -Raw -Encoding UTF8 'db\seeds\set\reset_business_data.sql' | mysql --default-character-set=utf8mb4 -h 127.0.0.1 -u erp_a erp
```

- **清空**：采购订单、入库单、库存余额与流水、应付、付款、核销、单号计数、登录会话
- **保留**：商品、供应商、仓库、用户（主数据不清，否则连采购单都开不出来）

执行后系统回到"只有主数据"的状态：各页面显示空态与"下一步该做什么"的引导，适合完整演示一遍从建档到核销。

## 运行

```powershell
go build -o bin/erp-server.exe ./cmd/server
.\bin\erp-server.exe
```

浏览器打开 <http://127.0.0.1:8080/products>。

## 数据库分两套迁移

| 目录 | 作用范围 | 谁来执行 |
|---|---|---|
| `db/migrations/set/` | **每个账套库**（`erp`、`erp_set02` …），表结构 + RBAC 框架 | 每建一个账套都要跑一遍 |
| `db/migrations/sys/` | **系统库** `erp_sys`（管理员、账套登记、管理端会话），全平台只有一份 | 只跑一次 |

`erp_sys` 需要单独授权（应用账号默认只对 `erp.*` 有权限）：

```sql
CREATE DATABASE IF NOT EXISTS erp_sys DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;
GRANT ALL PRIVILEGES ON erp_sys.* TO 'erp_a'@'localhost';
FLUSH PRIVILEGES;
```

## 一键启动

### Windows：双击（三个脚本）

| 脚本 | 起什么 | 窗口标题 | 是否自动打开页面 |
|---|---|---|---|
| `scripts\start-all.bat` | 同时起两个服务（各占一个窗口） | ERP Server / ERP SysAdmin | **不打开**，只打印两个地址 |
| `scripts\start-erp.bat` | 只起业务端 | `ERP Server :8080` | 打开业务端登录页 |
| `scripts\start-admin.bat` | 只起系统管理端 | `ERP SysAdmin :8081` | 打开管理端登录页 |

行为一致：**双击 → 自动编译对应服务 → 在当前窗口前台运行 → 关掉窗口即停止**。
`start-all` 会设 `NO_BROWSER=1` 再拉起两个子窗口，所以只起服务、不弹页面。

## 两端的身份与隔离

| 项 | 业务端 8080 | 系统管理端 8081 |
|---|---|---|
| 账号表 | 账套库 `users` | 系统库 `sys_admin` |
| 会话表 | 账套库 `sessions` | 系统库 `sys_sessions` |
| Cookie 名 | `erp_session` | `erp_sys_session` |
| 页面标识 | 侧栏「业务端 :8080」+ 顶部「业务端 · 账套 `<库名>`」 | 侧栏「系统管理」+ 顶部「系统管理端 :8081」 |

实测交叉访问（同浏览器携带对方 cookie）：业务端 cookie 访问 `/sets` → 303 回管理端登录页；管理端 cookie 访问 `/products` → 303 回业务端登录页。**两套登录互不通用。**

### Linux（systemd 部署机）

`start-linux.sh` 同时管理两个服务（`erp` 8080 + `erp-admin` 8081），健康检查也要两个都通过：

```bash
sudo ./scripts/start-linux.sh            # 启动两个服务
sudo ./scripts/start-linux.sh --restart  # 重启
./scripts/start-linux.sh --status        # 只查状态（两个服务 + 健康检查）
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
go build -o bin/erp-server-linux-amd64 ./cmd/server   # 业务端 8080
go build -o bin/erp-admin-linux-amd64  ./cmd/admin    # 系统管理端 8081
$env:GOOS=''; $env:GOARCH=''
```

产物为 ELF 可执行文件（模板与 CSS 已编入其中，服务器上不需要额外文件）。

## 部署（Linux / Rocky 9）

**已在 Rocky Linux 9.9 + MySQL 8.0.46 实机验证通过**：交叉编译 → 上传两个二进制 → 建库导表（`erp_sys` + `erp`）→ 两个 systemd 单元 → SELinux/firewalld → 完整业务闭环与多账套 / RBAC。

完整步骤见 **[deploy/README.md](deploy/README.md)**，要点：

| 内容 | 位置 |
|---|---|
| systemd 单元 | `deploy/erp.service`（业务端 8080）、`deploy/erp-admin.service`（管理端 8081）；共用一个 `EnvironmentFile=/etc/erp/erp.env` |
| 建库与账号 | `deploy/bootstrap.sql`（建 `erp` + `erp_sys` + 账号授权，含 `erp\_%`） |
| 表结构与种子 | `db/migrations/{set,sys}`、`db/seeds/{set,sys}`（详见 deploy/README.md 第 3 步） |
| 二进制安装位置 | `/usr/local/bin/erp-server`、`/usr/local/bin/erp-admin`（SELinux 标签 `bin_t`） |
| 环境变量 | `/etc/erp/erp.env`：`PORT` `ADMIN_PORT` `DB_DSN` `SYS_DSN` |
| 防火墙 | 需放行 8080/tcp **和** 8081/tcp |
| 启动脚本 | `scripts/start-linux.sh`（两个服务一起启停/查状态） |

## 目录约定

```
cmd/server/                业务端入口（8080），只做装配
cmd/admin/                 系统管理端入口（8081），只做装配
internal/domain/<业务域>/  账套内业务：product / supplier / purchase / inventory / finance / auth
internal/admin/sysadmin/   管理端业务域：管理员登录、账套登记
internal/admin/setusers/   账套内操作员与角色维护
internal/admin/provision/  建账套：建库 → 执行账套库迁移 → 初始操作员
internal/platform/         与业务无关的公共能力：config / store / web / form / decimal / docno / setpool / migrate
db/migrations/{set,sys}/   结构变更脚本（账套库 / 系统库），只能追加
db/seeds/{set,sys}/        种子数据脚本（账套库 / 系统库）
scripts/                   启动脚本（Windows 三个 bat / Linux 一个 sh）
deploy/                    部署产物：systemd 单元、建库脚本、部署手册
docs/                      学习日志等文档
```

## 开发约定

- 一次只实现一个小用例，做完即验证、即提交。
- 过账类动作必须在同一事务内完成：库存余额 + 库存流水 + 单据状态 + 应收应付。
- 金额与数量使用 `DECIMAL`，金额由后端计算，不接受客户端提交的值。
- 权限校验必须在后端完成，不信任客户端传来的身份。
- 数据库字符集统一 `utf8mb4`（MySQL 5.7 默认 latin1，必须显式指定）。
- 日志中不打印 DSN（含密码），也不把数据库内部错误回显给客户端。
