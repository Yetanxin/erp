# 学习日志（Learning Log）

## 这个文件干什么用

每完成一次代码改动，就在文末追加一条，写清"这次新增的内容，你需要掌握到什么程度"。

目的是把**推进项目**和**深入学习**两件事拆开：

- 主线对话（改代码的那个）只推进度，不被讲解占用过多上下文；
- 学习对话（另开一个）只做讲解和自测，每次只读一条 + 对应源码。

## 怎么用

1. 新开一个对话，第一句话发：

   > 读 `docs/learning-log.md` 的第 N 条，以及它引用的源码文件，逐项给我讲。讲完出 5 道自测题，只问不答，等我回答后再纠正。

2. 讲完后自己合上代码，尝试用**口头 3 句话**复述每一项 L1 内容。说不出来就是没掌握，不要往下走。
3. L3 的内容不用提前学，遇到报错或面试被问到时再查。

## 掌握程度分级（重要）

| 级别 | 标准 | 判断方法 |
|---|---|---|
| **L1 能讲** | 不看代码，能用 3 句话讲清它是什么、为什么这么设计、不这么做会怎样；能接住 2 层追问 | 合上代码口述 |
| **L2 能改** | 知道改动落在哪个文件、哪个函数，改错会出现什么现象；不需要背写法 | 能自己加一个小功能 |
| **L3 知道有** | 能说出它解决什么问题、大概在哪，需要时查得出来 | 被问到时不会说"没听过" |

**不要试图把所有代码都学到 L1。** 一个项目的代码量里，只有"每次请求都会经过的那条调用链"和"业务铁律"值得 L1；工具函数、配置解析细节、第三方库内部实现，L3 足够。

---

## 条目 1 · 项目骨架（首个提交）

**改动**：`go.mod`、`.gitignore`、`cmd/server/main.go`（只有 `/healthz`）

**L1 必须能讲**

- 一个 Go HTTP 服务的最小构成：`http.Server{Addr, Handler}` + `ListenAndServe`，两者各自的职责。
- Go 1.22 起的路由模式 `"GET /healthz"`：方法写进模式里，为什么能自动返回 405。
- `ReadHeaderTimeout` 的作用：不设会被 Slowloris 这类慢速攻击拖死连接。

**L2 能改**

- `cmd/server/` 为什么放在子目录而不是根目录（以后要加 `cmd/migrate`、`cmd/seed`）。

**L3 知道有**

- `.gitignore` 的每一行（知道 `bin/`、`.env` 为什么不能进仓库就行）。

---

## 条目 2 · 配置 + 数据库连接池 + 健康检查

**改动**：`internal/config/config.go`、`internal/store/mysql.go`、`cmd/server/main.go`（加入 db）、`.env`、`.env.example`

**L1 必须能讲**

1. `sql.Open` 和 `Ping` 的区别：`Open` 只校验 DSN 格式并记住驱动名，**不建连接**；不 Ping 就会出现"启动看起来正常、第一个请求才炸"。这叫 fail fast。
2. 连接池四个参数，每个说清"设小了 / 设大了分别会怎样"：
   - `MaxOpenConns`：同时在用的连接上限，超过的请求排队（不是继续开连接把库压垮）。
   - `MaxIdleConns`：空闲保留数，太小会反复 TCP 握手 + 认证，表现为偶发慢请求。
   - `ConnMaxLifetime`：连接寿命，**必须明显短于 MySQL 的 `wait_timeout`**（5.7 默认 28800 秒），否则会拿到服务端已单方面断开的"半死连接"，报 `invalid connection`。
   - `ConnMaxIdleTime`：空闲多久回收，用于低峰期收缩。
3. `*sql.DB` 不是"一个连接"，而是**并发安全的连接池句柄**：整个进程一个，不要每请求 Open，用完要 Close。
4. 健康检查语义：进程活着 ≠ 服务可用。依赖挂了必须返回 **503**，返回 200 会把故障藏起来，让负载均衡继续导流量。
5. 为什么日志里绝不打印 DSN：里面有明文密码，日志文件本身就是泄露点。
6. 为什么错误详情只写服务端日志、不写响应体：避免把库名、账号、内网地址回显给外部。

**L2 能改**

- `.env` 解析的四条规则；"已存在的环境变量优先、不被 .env 覆盖"这条为什么必要（生产机误留 .env 就会覆盖注入的正确配置）。
- `handleHealth(db)` 为什么用"返回 handler 的函数"而不是包级全局 `db`：依赖显式、可测试、不引入共享可变状态。
- `errors.Is(err, http.ErrServerClosed)` 为什么要排除：它是主动关闭的预期错误，不是启动失败。

**L3 知道有**

- `_ "github.com/go-sql-driver/mysql"` 空导入的原理（执行它的 `init()` 向标准库注册驱动）。
- `go.mod` 里的 `go 1.25.0` 与 `GOTOOLCHAIN=auto`：驱动 v1.11.0 要求 Go ≥ 1.25，本机 1.24.1 会自动下载 go1.26.11 来编译。
- `filippo.io/edwards25519` 是驱动的间接依赖，不用管。

**自测题（先自己答，再去看代码）**

1. `sql.Open` 返回 nil error，能说明数据库可连吗？
2. `MaxOpenConns=20`，第 21 个并发请求会发生什么？
3. 不设 `ConnMaxLifetime` 可能遇到什么错误？和 MySQL 的哪个参数有关？
4. 数据库宕了，`/healthz` 返回 200 会带来什么后果？
5. 为什么 `w.WriteHeader` 必须在 `w.Write` 之前调用？
6. 把 `*sql.DB` 写成包级全局变量，相比参数传递，坏处是什么？

---

## 踩坑记录（面试里很有用，都是真实故障）

| 现象 | 真正原因 | 结论 |
|---|---|---|
| `go : 无法将"go"项识别为...`，但 `C:\Program Files\Go\bin\go.exe` 存在 | 系统 PATH 里的条目被写成 `\Program Files\Go\bin`（丢了盘符 `C:`），Windows 对不存在的 PATH 段**静默跳过**，表现成"命令不存在" | 判断顺序：`where` 找不到 → 检查 exe 是否存在 → 存在就是 PATH 问题。改 PATH 后**必须开新终端**（进程环境是创建时的快照） |
| `Error 1044 (42000): Access denied for user 'erp_a'@'localhost' to database 'erp'` | 只执行了 `CREATE USER`，没执行 `GRANT`；用户存在不等于有权限 | `CREATE USER` 只建账号，权限是独立对象；`SHOW GRANTS FOR CURRENT_USER()` 可自查 |


---

## 条目 3 · 第一个迁移与 products 表

**改动**：`migrations/0001_init.sql`（建 `products` 表）

**L1 必须能讲**

1. 主键为什么是 `BIGINT UNSIGNED AUTO_INCREMENT`：给足空间（`INT` 约 21 亿，长期单据累计有耗尽风险）、无负数语义、自增在主键上等值于顺序写入（B+ 树尾插），避免随机主键造成页分裂。
2. 金额/数量为什么必须是 `DECIMAL` 而不能是 `FLOAT`/`DOUBLE`：浮点是二进制近似，`0.1+0.2 != 0.3`，累加几千行明细后差额会变成真实的对账差异。`DECIMAL(12,4)` 表示总共 12 位、其中小数 4 位，即整数部分最多 8 位（最大约 9999 万）。
3. SKU 唯一性为什么必须由**数据库唯一索引**兜底：应用层"先查后插"在并发下会两个请求同时查不到、双双插入。唯一索引在数据库层面保证唯一，插入冲突返回 `Error 1062`，应用捕获后提示"编码已存在"。
4. 商品为什么用 `status` 停用而不是 `DELETE`：商品一旦被采购单/销售单引用，物理删除会破坏历史单据的追溯性（报表、对账都查不到这个商品了）。ERP 里基础资料几乎都是"停用"而非"删除"。
5. 迁移文件为什么只能追加、不能修改已执行的：数据库结构是有历史的，修改旧文件会让新环境与已有数据环境的结构出现不可追溯的差异，排障时无法判断哪一步不同。

**L2 能改**

- 每个字段的类型与长度怎么定：`VARCHAR(32)` 装编码、`VARCHAR(128)` 装名称、`VARCHAR(16)` 装单位。
- 时间为什么用 `DATETIME` 而非 `TIMESTAMP`（后者 2038 年溢出 + 隐式时区转换），以及 `ON UPDATE CURRENT_TIMESTAMP` 交给数据库维护 `updated_at` 的好处（应用层忘写这种 bug 很难发现）。
- 复合索引 `(status, id)` 的最左前缀：能支撑 `WHERE status=1 ORDER BY id`，也能支撑只按 `status` 过滤；但**不能**支撑只按 `id` 过滤。
- 索引命名前缀 `uk_` / `idx_` 的约定意义。

**L3 知道有**

- `utf8mb4_general_ci` 的 `ci` = case insensitive，因此 `'sp-0001'` 与 `'SP-0001'` 在唯一索引上被视为重复（对商品编码而言这是期望行为）。若要区分大小写应改用 `utf8mb4_bin`。
- MySQL 5.7 行格式下索引前缀上限 767 字节，utf8mb4 每字符 4 字节，所以 `VARCHAR` 过长又需要索引时会报错（本项目未触及）。
- 5.7 会解析 `CHECK` 约束但**不实际执行**，所以约束只能用唯一索引 / 非空 / 外键来表达。

**自测题**

1. 用 `FLOAT` 存单价，什么场景下会导致账对不上？给出具体例子。
2. 两个用户同时新建编码都是 `SP-0001` 的商品，只有应用层查重会发生什么？数据库层如何兜住？
3. `DECIMAL(12,4)` 能表示的最大值是多少？如果插入 99999999.99999 会发生什么？
4. 为什么停用商品比删除商品更正确？停用后历史单据还能正常查询，靠的是哪些字段？
5. `KEY idx_products_status_id (status, id)` 能加速 `WHERE id = 5` 吗？为什么？

---

## 踩坑记录（续）

| 现象 | 真正原因 | 结论 |
|---|---|---|
| `mysql ... < file.sql` 在 PowerShell 里报"系统找不到指定的文件" | `<` 是 cmd 的重定向语法，PowerShell 用 `<` 表示"小于"，不解析重定向 | 用 `Get-Content -Raw \| mysql` 管道，或改用 cmd 调用 |
| 迁移执行成功但中文注释/数据乱码 | PowerShell 5.1 默认按系统 ANSI（GBK）把字符串编码后喂给原生命令，而客户端以为是 UTF-8 | 管道前设 `$OutputEncoding = UTF8`，并给 mysql 加 `--default-character-set=utf8mb4` |
| `--init-file` 报 unknown variable | MySQL 5.7 的 **mysql 客户端**没有这个参数（那是 mysqld 的） | 客户端想读文件就用管道或 `source` |
| 管道执行 SQL 报 `ERROR 1064 ... near '﻿SHOW TABLES'` | PowerShell 往原生命令写字符串时用了**带 BOM 的 UTF-8**，BOM 字节被当成 SQL 的一部分 | 用 `New-Object System.Text.UTF8Encoding $false`（`$false` = 不写 BOM） |

---

## 条目 4 · 商品列表页（第一条端到端链路）

**改动**：`internal/product/{model,repo,handler}.go`、`internal/web/render.go`、`internal/web/templates/{layout,product_list}.html`、`internal/web/static/app.css`、`cmd/server/main.go`（装配）、`seeds/demo_products.sql`

**L1 必须能讲**

1. **一条请求的完整链路**：`GET /products` → ServeMux 匹配 → `Handler.List` → `Repo.List`（SQL）→ 模板 `Render` → HTML。这是整个项目的骨架，后面所有功能都是这条链的重复。要能说出每一步"输入什么、输出什么、失败会怎样"。
2. **为什么 `rows.Close()` 是 `defer`，以及漏掉会怎样**：`rows` 持有池里的一条连接，不关闭等于借了不还；连接池耗尽后所有请求都会卡在等连接上（现象是"服务卡死，CPU 不高，数据库连接数打满"）。
3. **为什么必须检查 `rows.Err()`**：`rows.Next()` 返回 false 有两种含义——读完了，或中途出错。只有 `rows.Err()` 能区分；漏掉它，查询失败会被当成"数据只有这么多"，是最隐蔽的一类 bug。
4. **`html/template` 的自动转义**：模板输出会按 HTML 上下文转义，`<script>` 会变成 `&lt;script&gt;`。这是本项目对 XSS 的第一道防线，**不要为了"能显示富文本"去用 `template.HTML` 绕过它**。已实测验证（插入 `<script>alert(1)</script>` 作为商品名，页面输出为转义文本）。
5. **模板在启动时解析、失败即启动失败**：把"模板语法错误"从运行期问题变成部署期问题，避免用户点开页面才 500。
6. **为什么每个页面单独 `ParseFS`**：所有页面都定义 `{{define "content"}}`，塞进同一个模板集合会互相覆盖（后解析的胜出），结果是访问 A 页面看到 B 的内容。

**L2 能改**

- 依赖注入：`NewHandler(repo, renderer)` 用参数传依赖，而不是包级全局变量。
- `QueryContext(r.Context(), ...)` 的取消传播：客户端断开 → context 取消 → SQL 中止。
- DECIMAL 扫进 `string` 而不是 `float64`，理由是"数据库已解决的精度问题不要在应用层再引入一遍"。
- `//go:embed templates static` + `fs.Sub` + `http.StripPrefix` + `http.FileServer` 的组合：静态资源打进二进制，部署只需一个可执行文件。
- `"GET /{$}"` 与 `"GET /"` 的区别：前者只匹配根路径，后者会兜住所有未匹配路径（会导致本该 404 的请求返回首页）。
- 响应错误用 `http.Error`，且**不把 err 直接写进响应体**（防止泄露表名/SQL 片段）。

**L3 知道有**

- `Renderer` 用 `map[页面名]*template.Template` 缓存，属于"启动时预解析"策略；页面很多时可以考虑按目录自动发现。
- CSS 类名（`.grid`、`.tag-on`）纯展示，不影响逻辑。
- `template.ExecuteTemplate(w, "layout", data)` 里的 `"layout"` 来自 `{{define "layout"}}`。

**自测题**

1. 描述 `GET /products` 从进来到返回 HTML 的完整链路，标出每一步可能失败的点。
2. 如果忘记 `defer rows.Close()`，线上会观察到什么现象？
3. 只写 `for rows.Next() {}` 而漏掉 `rows.Err()`，什么情况下会静默返回不完整数据？
4. 商品名里写 `<img src=x onerror=alert(1)>`，页面上会发生什么？为什么不用改代码就安全？
5. 把所有模板一次性 `ParseFS` 进一个集合，会出现什么问题？现象是什么？
6. `mux.HandleFunc("GET /products")` 与 `mux.HandleFunc("/products")` 有什么区别？

---

## 条目 5 · 新增商品（service 登场 + PRG + 唯一约束）

**改动**：`internal/product/service.go`（新增）、`internal/product/repo.go`（加 `Create`）、`internal/product/handler.go`（加表单与提交）、`internal/web/templates/product_new.html`、`app.css`、`cmd/server/main.go`（路由）

**L1 必须能讲**

1. **PRG（Post/Redirect/Get）**：提交成功后返回 **303** 而不是直接返回列表 HTML。原因：如果直接渲染页面，用户按 F5 会重放 POST，商品就被创建两次。303 让浏览器改用 GET 访问新地址，刷新只重放 GET。为什么用 303 而不是 301/302：303 语义明确是"用 GET 去访问另一个地址"。
2. **唯一性只在数据库层保证**：service 里**故意不写**"先按 SKU 查一次再插入"。那种写法在并发下依然会重复（两个请求同时查不到 → 双双插入）。正确做法是让唯一索引兜底，repo 捕获 `Error 1062` 并翻译成领域错误 `ErrSKUExists`。
3. **错误翻译的边界**：`*mysql.MySQLError` 只出现在 repo（唯一知道 MySQL 的层），handler 只认 `errors.Is(err, ErrSKUExists)`。这样上层不依赖具体数据库。
4. **校验必须在后端**：表单页写了 `novalidate`，故意关掉浏览器校验——浏览器校验只是体验优化，任何人用 curl 都能绕过。后端校验是唯一可信的。
5. **DECIMAL 用字符串校验**：用正则 `^(0|[1-9]\d{0,7})(\.\d{1,4})?$` 限制整数 8 位、小数 4 位，全程不碰 float。插入时把字符串原样传给驱动，由 MySQL 精确转换成 DECIMAL（实测 12.3456 存成了 12.3456，而不是 12.345599…）。
6. **HTTP 状态码的语义映射**：字段校验失败 → 400；编码与已有数据冲突 → 409；数据库/系统异常 → 500 且不泄露细节。

**L2 能改**

- `FieldError` + 指针接收者的 `Get()`：模板第一次打开时 `.Errors` 是 nil，方法内部判空返回空串，避免模板 panic。模板写法 `{{with .Errors.Get "sku"}}`。
- 校验失败时**回填用户输入**（用未清洗的原始值），避免用户重填。
- 长度校验用 `utf8.RuneCountInString` 而不是 `len()`：`"商品"` 是 2 个字符但 6 个字节，MySQL `VARCHAR(n)` 的 n 是字符数。
- 空价格/空库存补默认值 `"0"`。
- `http.MaxBytesReader(w, r.Body, 1<<20)` 限制请求体大小，防止超大表单耗尽内存。
- `CreateInput` 作为 service 的输入类型，与表结构解耦（handler 负责把 `r.PostFormValue` 映射进来）。
- service 现在是模块唯一入口，`List` 也收拢进来（空转发但边界统一）。

**L3 知道有**

- `status` 列在 INSERT 语句里没写，走 DDL 的 `DEFAULT 1`，避免"默认值"有两处定义。
- 模板里 `inputmode="decimal"` 只影响移动端键盘，不参与校验。
- 正则里的 `(0|[1-9]\d{0,7})` 排除了 `012` 这种前导零写法。

**自测题**

1. 提交成功后如果直接返回列表页（不重定向），用户按 F5 会发生什么？换成 303 后又发生什么？
2. 为什么"先 SELECT 查重、再 INSERT"在并发下不安全？请描述两个请求交错的具体时序。
3. `errors.As(err, &mysqlErr)` 和 `errors.Is(err, ErrSKUExists)` 各自用在什么场景？区别是什么？
4. 前端写了 `required`，后端还要校验吗？为什么？
5. 如果价格字段用 `strconv.ParseFloat` 校验再插入，可能引入什么问题？
6. 校验失败返回 400 并重新渲染表单时，为什么要回填用户刚填的值？

---

## 条目 6 · 供应商模块 + 抽取共享错误类型

**改动**：`migrations/0002_create_suppliers.sql`、`internal/supplier/{model,repo,service,handler}.go`、`internal/form/errors.go`（新增）、`internal/web/templates/supplier_*.html`、`layout.html`（导航）、`cmd/server/main.go`（路由）、`seeds/demo_suppliers.sql`

**L1 必须能讲**

1. **新增一个模块的标准步骤**（以后每个模块都照抄这个顺序，不要凭感觉发挥）：
   ① 写迁移 SQL → ② model（读模型）→ ③ repo（SQL）→ ④ service（校验/规则）→ ⑤ handler（HTTP）→ ⑥ 模板 → ⑦ 在 `main.go` 装配与注册路由 → ⑧ 执行迁移 → ⑨ 编译 + 端到端验证。
   顺序的原因：每一步只依赖前一步，任何一步做错都能立刻被下一步的编译或运行暴露。
2. **抽取 `internal/form` 的时机与理由**：第二个模块出现同样的"字段→错误提示"结构时才抽（rule of three：第三次再抽往往已经写了三份；两次时还没看清共性）。抽早了会做出错误抽象，抽晚了会有两份逐渐走偏的实现。
3. **供应商为什么是采购闭环的前置主数据**：采购订单必须指明"向谁买"，所以供应商表先落地。ERP 里所有单据都依赖主数据（商品/供应商/客户/仓库），主数据不完整就开不出单据。
4. **幂等种子数据**：`ON DUPLICATE KEY UPDATE` 让脚本可重复执行，不会每次跑都插一批重复行。开发环境反复初始化时这点很关键。

**L2 能改**

- 供应商与商品的差异：没有金额/数量字段，所以校验只剩"必填 + 长度"；这说明校验规则跟着**字段语义**走，不是照抄。
- `form.FieldError` 的 `Get()` 允许 nil 接收者，模板 `{{with .Errors.Get "code"}}` 在无错误时也安全。
- `Get()` 里 `Add()` 对同一字段只保留第一条错误的取舍（先发现的通常更根本，也避免一个字段刷出三行提示）。
- 导航栏加一项需要改 `layout.html`，因为它是所有页面的公共外壳。

**L3 知道有**

- `ON DUPLICATE KEY UPDATE ... VALUES(col)` 是 MySQL 5.x 写法（8.0.20 起建议 `AS new` 别名），5.7 只能用前者。
- 供应商地址是单行文本，V1.0 不做省市区结构化（属于主数据治理，不在核心闭环内）。

**自测题**

1. 新增一个业务模块，你会按什么顺序写文件？为什么这个顺序能让错误尽早暴露？
2. 为什么 `form.FieldError` 要抽成独立包，而不是两个模块各自定义一份？抽取时机如何判断？
3. `ON DUPLICATE KEY UPDATE` 让种子脚本幂等，那如果想让某个字段"只在首次插入时设置、之后不被覆盖"，该怎么做？
4. 供应商表的 `status` 字段和商品表用法一致，这个字段解决的是什么问题？删掉改用 `DELETE` 会带来什么后果？

---

## 条目 7 · 采购订单建单（事务 + 单号 + 明细快照）

**改动**：`migrations/0003_create_purchase_orders.sql`、`internal/purchase/{model,repo,service,handler}.go`、`internal/decimal/decimal.go`（新增）、`internal/web/templates/purchase_order_*.html`、`layout.html`、`cmd/server/main.go`、`internal/product/service.go`（改用 decimal 包）

**L1 必须能讲**

1. **事务边界这次是真的用上了**：`取单号 → 写表头 → 写明细 → 回填合计` 必须同一个事务。分开提交会出现两种残缺数据：单号被消耗但单据没生成；或者有表头没明细。要能说清"哪一步失败会留下什么烂账"。
2. **单号生成不能"查最大号 + 1"**：那条 SELECT 与后面的 INSERT 之间没有锁，两个并发请求会读到同一个最大值，生成相同的单号。本项目用"每天一行计数器"（`doc_no_seq`），靠 `UPDATE ... seq = seq + 1` 的行锁把并发串行化。为什么是 `ON DUPLICATE KEY UPDATE`：当天第一次插入用 1，之后都是自增，一句 SQL 搞定"没有就建、有就加"。
3. **实测对比：单号没有空洞，自增 ID 有空洞**。本次测试里有一次建单因为在事务中查到"商品已停用"而回滚：
   - `doc_no_seq.seq` 的 +1 跟着回滚 → 单号仍是 0001/0002/0003 连续；
   - `purchase_orders.id` 的自增值**不会回滚** → id 从 1 直接跳到 3。
   这说明"业务单号"和"数据库主键"是两种东西：单号给人看（要连续、好对账），主键给系统用（只保证唯一）。不要把自增 ID 当作业务含义来用。
4. **明细里的 `product_sku / product_name / unit` 是快照，不是冗余**：商品改名、改规格后，三个月前的订单必须和当时打印出来的一致，否则对账无从谈起。
5. **金额计算交给 MySQL 的 DECIMAL**：`ROUND(quantity * unit_price, 2)`。Go 里没有原生定点数，用 float64 算 `0.5 * 23.75` 可能得到 `11.874999...`。实测：`3 × 18.4567 = 55.3701 → 55.37`，`0.5 × 23.75 = 11.875 → 11.88`（四舍五入到分）。代价是金额规则藏在 SQL 里、单测不便——这个取舍要能讲出来。
6. **明细校验的三条规则**：至少一行、同一商品只能一行（V1.0 简化）、数量必须 > 0 且最多 3 位小数。

**L2 能改**

- `r.PathValue("id")` 与路由 `"GET /purchase-orders/{id}"` 的配合。
- 表单行命名 `product_id_1..5` / `quantity_N` / `unit_price_N`，与错误 key `quantity_2` 的对应关系（`fieldName(prefix,row)` 一处定义，两处使用）。
- 校验失败重新渲染时要**重新查下拉选项**（期间可能有商品被停用）+ 回填已填内容。
- 外键只加在 `purchase_order_items.order_id → purchase_orders.id`（组合关系），主数据不加外键（只停用不删除，便于归档/分库）。
- `internal/decimal` 的存在意义：格式规则与 DDL 的 DECIMAL(p,s) 必须一致，散落多处迟早漏改。

**L3 知道有**

- `COALESCE(SUM(amount), 0)`：没有明细时 SUM 返回 NULL，用 COALESCE 兜成 0。
- 状态用 `iota` 常量 + `StatusText/StatusClass/IsDraft` 方法，模板里不写魔法数字。
- 固定 5 行明细的取舍：动态增行需要前端 JS，与当前阶段的核心能力无关。

**自测题**

1. 建单时如果"取号"和"写表头"是两个独立事务，失败时分别会留下什么问题？
2. 为什么 `SELECT MAX(order_no) + 1` 在并发下会出错？请描述两个请求的时序。
3. 为什么单号不能有空洞，而自增 ID 可以有空洞？本次测试里两者的表现分别是什么？
4. 商品改名后，历史订单打印出来应该显示旧名还是新名？靠什么字段实现？
5. 如果金额用 `float64` 在 Go 里计算，`0.5 × 23.75` 可能出现什么结果？本项目怎么规避？
6. 明细只校验了"同一商品只能一行"，真实 ERP 通常怎么做？为什么要那样做？

---

## 踩坑记录（续 2）

| 现象 | 真正原因 | 结论 |
|---|---|---|
| 新增路由后页面 404，但数据库和代码都正常 | 跑的是旧的 `bin/erp-server.exe`（只执行了 `go build ./...`，没有重新 `-o` 生成二进制） | 改完代码要先重建二进制再验证；`go build ./...` 只做编译检查，不产出目标文件 |
| PowerShell 内联写 `function ...` 后报"此时不应有 &" | 一长串带分号的内联函数/管道解析歧义 | 把测试逻辑写成 `.ps1` 脚本文件再执行；注意脚本含中文时要存成 UTF-8 **带 BOM**（PS 5.1 按 ANSI 读无 BOM 文件会乱码） |

---

## 条目 8 · 采购审核与入库（库存余额 + 流水）

**改动**：`migrations/0004_create_receipts_and_inventory.sql`、`internal/purchase/{model,repo,service,handler}.go`、`purchase_order_detail.html`、`app.css`、`main.go`

**L1 必须能讲**

1. **入库事务的 5 步**：校验状态 → 生成入库单（单号+表头+明细）→ 累加库存余额 → 写库存流水 → 订单改"已完成"。任一步失败全部回滚，绝不能出现"库存加了但订单还是已审核"。
2. **余额与流水的分工**：余额回答"现在有多少"（快查），流水回答"怎么变成这么多"（追溯）。余额是流水的**累加结果**，因此可用 `SUM(quantity_delta) = quantity` 做账实核对（本次实测两个商品都一致）。
3. **防重复过账的三道防线**（这是 ERP 面试高频题）：
   - 第 1 道：状态机，只有"已审核"才能入库，重复请求会得到 409；
   - 第 2 道：`purchase_receipts` 上的 `UNIQUE KEY uk_pr_order (order_id)`，一张订单只能有一张入库单；
   - 第 3 道：`inventory_movements` 上的 `UNIQUE KEY (biz_type, biz_id, product_id)`，同一来源同一商品只能有一条流水。
   只靠应用层 if 判断是不够的：并发/重试/直接构造请求都可能绕过。
4. **`FOR UPDATE` 的作用**：审核/入库前先锁住订单行，两个人同时点按钮时后一个会等待，读到最新状态后得到"状态不允许"，而不是两边都以为自己是第一个。
5. **业务判断而非教条**：审核要求"供应商与商品仍启用"（否则放行到入库才失败，提示会很奇怪）；**入库不校验商品启用**——货已经到仓库了，拒绝入库只会造成账实不符。
6. **状态变更用 POST**：GET 必须是只读的，否则浏览器预取、爬虫、误点链接都会改数据。

**L2 能改**

- `nextDocNo` 一处实现同时服务 PO/PR，以后 SO（销售订单）直接复用。
- 库存 upsert：`INSERT ... ON DUPLICATE KEY UPDATE quantity = quantity + VALUES(quantity)`，靠唯一键 `(warehouse_id, product_id)` 命中。
- `balance_after` 快照：写完余额后在同一事务内读回，写进流水，形成可追溯链（实测 3.000 → 6.000）。
- 详情页按 `IsDraft / IsApproved` 渲染不同按钮；操作失败时用 `renderDetail` 带 409 + 提示，而不是简单报错页。
- 错误映射：状态冲突用 409，字段校验用 400。

**L3 知道有**

- MySQL 5.7 的 `VALUES(col)` 在 upsert 中引用"本应插入的值"（8.0.20 起建议用别名写法）。
- V1.0 单仓库固定 `warehouse_id = 1`，但表结构已留字段，将来加仓库不改表。
- 库存写入逻辑目前内联在 purchase 的 repo 里（为了与订单状态同一事务）；等销售出库也要写库存时，再抽成 inventory 模块并传入 tx —— 这仍是 rule of three。

**自测题**

1. 入库事务里第 4 步（写流水）失败，数据库应该是什么状态？如果事务漏了会怎样？
2. 用户连点两次"确认入库"，可能造成重复记账吗？本项目有哪几道防线？分别在哪一层？
3. 为什么"余额"和"流水"都要存？只存余额会丢失什么能力？
4. 估算库存时发现 `SUM(quantity_delta)` 与 `quantity` 不一致，可能的原因有哪些？
5. 为什么审核时校验商品启用，入库时却不校验？换你会怎么做？
6. 如果把"审核"做成 `GET /purchase-orders/1/approve` 链接，会有什么风险？

---

## 条目 9 · 库存查询页（只读模块）

**改动**：`internal/inventory/{model,repo,handler}.go`、`inventory_list.html`、`app.css`、`layout.html`（导航）、`main.go`

**L1 必须能讲**

1. **为什么库存的"读"和"写"分在两个模块**：写入必须和"来源单据 + 余额 + 流水 + 单据状态"处在同一个事务里，因此留在 `purchase/repo.go`；查询没有这种约束，单独成模块，页面直接依赖 repo。等销售出库也要写库存时（第三个使用者），再把写入抽成 inventory 的"接收 tx"函数——这仍是 rule of three。
2. **低库存为什么在 SQL 里判断**：`(b.quantity < p.safety_stock)` 是 DECIMAL 之间的精确比较。如果把它搬到 Go，就要先把两个 DECIMAL 字符串转成数字，等于又把精度问题请回来。
3. **流水的符号约定**：`quantity_delta` 入库为正、出库为负，所以"对某商品所有流水求和 = 当前余额"天然成立，这是账实核对的校验式（上一轮实测两个商品都一致）。
4. **只读模块不建 service 层**：service 的价值在于承载业务规则和事务边界。库存查询两者都没有，硬加一层只做转发会让调用链多一跳（与当初商品列表页的处理一致）。
5. **没有分页的现状与代价**：现在用 `LIMIT 200/50` 兜住页面体积，数据量大时会出现"看不到早期流水"的问题，正确做法是按时间范围过滤 + 分页。

**L2 能改**

- `(m.quantity_delta > 0) AS inbound`：方向判断也交给数据库，Go 侧只接收 bool。
- 连表带出 `p.sku / p.name` 用于展示；注意这和订单明细里的"快照列"不是一回事——页面展示当前主数据，单据里保留历史快照。
- 模板通过 `{{.BizTypeText}}`、`{{.LowStock}}` 展示，不在模板里写业务映射。
- `{{if .Inbound}}num-in{{else}}num-out{{end}}` 的返回样式处理。

**L3 知道有**

- CSS 类 `.tag-warn`、`.num-in/.num-out` 只影响视觉。
- 库存页目前是"所有仓库混合展示"（V1.0 只有一个仓库），多仓库时应加仓库筛选。

**自测题**

1. 如果把库存查询也放进 purchase 模块，会有什么问题？反过来，把库存写入放进 inventory 模块需要解决什么？
2. 为什么低库存比较不放在 Go 里做？举一个可能出错的例子。
3. `SUM(quantity_delta)` 与 `quantity` 不一致，说明哪里出了问题？排查顺序是什么？
4. 只读模块不加 service 层，什么情况下你会改变这个决定？
5. 页面只显示最近 50 条流水，会计或仓管要查三个月前的某笔入库，你怎么改？

---

## 条目 10 · 应付账款（与入库同事务生成）

**改动**：`migrations/0005_create_accounts_payable.sql`、`internal/purchase/{repo,model}.go`（入库时生成应付、详情页带出应付单号）、`internal/finance/{model,repo,handler}.go`、`payable_list.html`、`main.go`、`layout.html`

**L1 必须能讲**

1. **应付为什么必须与入库同一个事务**：货收了就欠钱，这是同一业务事实的两面。分两个事务的结果是"库存加了、应付没生成"，月底对账时这笔钱凭空消失，而且很难查（库存有水、单据没账）。
2. **应付金额不在财务侧重算**：直接取入库单金额，"应付 = 入库金额"永远成立。重算会带来两个口径（运费、折扣、税额不同步），对账时无法解释差异。
3. **`uk_ap_receipt` 的作用**：一张入库单只能生成一张应付，防止入库重试/并发造成重复挂账。这是"数据层面的业务规则"，比应用层 if 可靠。
4. **单号按"类型 + 日期"分段**：`doc_no_seq` 主键是 `(doc_type, biz_date)`。实测跨天后 PR 的序号从 1 重新开始（12-11 是 2，12-12 是 1），而 PO/AP 各自独立计数。要能解释"为什么单号里带日期"（人按天对账、方便口头沟通）。
5. **未结金额不存字段、现算**：`amount - settled_amount`。存两列就有不同步风险，算出来永远一致（这是"派生数据"与"冗余数据"的经典取舍）。

**L2 能改**

- 入库事务现在有 6 步：校验状态 → 入库单 → 明细 → 余额 → 流水 → 应付 → 订单完结（第 6 步是状态更新）。加步骤时仍要保证"要么全成、要么全不成"。
- `ReceiptByOrder` 用 `LEFT JOIN` 关联应付：兼容"升级前已入库但没有应付"的历史数据，页面显示"未生成"而不是报错。
- 状态 0/1/2（未结清/部分结清/已结清）现在只会出现 0，1/2 等核销功能上线后才会出现——先建模、后使用，避免到时候改表。
- 应付单号复用 `nextDocNo(tx, "AP")`，与 PO/PR 同一套取号逻辑。

**L3 知道有**

- `due_date` 字段已留但暂不使用（账期/账龄分析属于后续版本）。
- `idx_ap_supplier_status (supplier_id, status)` 是为"按供应商查未结清应付"准备的对账索引。
- 财务包目前只有查询，没有 service 层；付款/核销进来时会需要（有事务和金额校验）。

**自测题**

1. 如果应付在入库事务之外单独生成，失败时会出现什么数据状态？怎么排查？
2. 为什么应付金额不重新计算？重新计算会带来哪些"对不上账"的场景？
3. 一张入库单重复生成了两张应付单，会造成什么业务后果？数据库层怎么阻止？
4. 单号里为什么带日期？`doc_no_seq` 的主键为什么是 `(doc_type, biz_date)`？
5. "未结金额"选择现算而不是存字段，好处和代价分别是什么？

---

## 条目 11 · 登录与会话（服务端会话 + bcrypt）

**改动**：`migrations/0006_create_users_and_sessions.sql`、`seeds/admin_user.sql`、`internal/auth/{model,repo,service,middleware,handler}.go`、`internal/web/context.go`、`login.html`、`layout.html`、各模块 handler（嵌入 `web.Base`）、`main.go`（公开/受保护路由分组）、`purchase`（`created_by` 接真实用户）

**L1 必须能讲**

1. **为什么用服务端会话而不是签名 Cookie**：会话表能"立即踢人"（用户停用/改密后删行即生效）；签名 Cookie 只能等自然过期。代价是每请求多一次主键查询。
2. **密码存储**：bcrypt 是**故意慢**的哈希，自带随机盐，`CompareHashAndPassword` 内部做恒定时间比较。绝不能存明文，也不该用 MD5/SHA256（速度太快，GPU 可暴力破解）。
3. **登录失败不区分"用户不存在"和"密码错误"**：分开提示等于送给攻击者一个用户名枚举接口。
4. **身份只能来自服务端会话**：`web.UserFromContext` 里的用户是中间件从 `sessions` 表查出来的，绝不接受表单/URL 里的 user_id。`created_by` 也从会话取（实测：登录后建单 `created_by=admin`，之前是 `system`）。
5. **Cookie 三属性**：`HttpOnly`（JS 读不到，降低 XSS 窃取风险）、`SameSite=Lax`（跨站请求不带 Cookie，缓解 CSRF）、`Secure`（HTTPS 才下发；本地 http 关闭）。
6. **未登录 → 303 跳登录页；权限不足 → 403**（权限是下一步）。两者语义不同，混用会造成"没权限也跳登录页"的困惑。

**L2 能改**

- `web.Base` 被所有 page 结构体**嵌入**：模板里 `{{.Title}}`、`{{.User}}` 照旧可用（Go 字段提升），不需要改任何模板表达式。
- 会话校验放在 SQL 里一次判完：`token 存在 + expires_at > NOW() + users.status = 1`。过期时间用数据库 `NOW()`，不信任客户端时间。
- 登录时顺手 `DELETE FROM sessions WHERE expires_at <= NOW()`，防止表无限增长（失败不影响登录）。
- 受保护路由集中用 `protected(...)` 包裹注册，新增路由时"是否需要登录"一目了然。
- 登出用 POST（GET 会被 `<img src="/logout">` 之类的跨站请求利用）。
- 看过期/失效 Cookie 时顺手清掉浏览器里的死 Cookie，否则用户会被反复踢回登录页。

**L3 知道有**

- `go.mod` 现在是 `go 1.26.0`（`golang.org/x/crypto` 的要求），靠 `GOTOOLCHAIN=auto` 自动下载工具链。
- 演示账号 `admin/admin123` 写在 `seeds/admin_user.sql`，哈希由 bcrypt 生成，正式部署必须改。
- 会话固定有效期 12 小时，不做"滑动续期"（活跃时自动延长）——需要的话在中间件里更新 `expires_at`。

**自测题**

1. 用签名 Cookie（JWT 风格）存 user_id，用户被停用后会发生什么？服务端会话怎么解决？
2. 为什么不能用 SHA256 存密码？bcrypt 的"慢"具体防的是什么攻击？
3. 登录失败时如果提示"该用户不存在"，攻击者能获得什么信息？
4. `HttpOnly` 和 `SameSite` 分别防什么？为什么不能把会话放 localStorage？
5. 未登录访问 `/products` 返回 303，而已登录但没有权限时应返回什么？为什么不能都返回 303？
6. 如果 `created_by` 从表单字段取，会发生什么？怎么伪造？

---

## 踩坑记录（续 3）

| 现象 | 真正原因 | 结论 |
|---|---|---|
| PowerShell 用 `Invoke-WebRequest` 读 401 响应体得到空字符串，但 curl 能拿到 1231 字节 | .NET 对 401 响应会尝试走认证流程，异常对象上的响应流已被消费 | 测试 401/403 这类响应体时用 `curl.exe` 复核，别只信 PowerShell 的结果 |

---

## 条目 12 · 付款登记（金额上限校验 + 单号抽公共包）

**改动**：`migrations/0007_create_payments.sql`、`internal/finance/{model,repo,service,handler}.go`、`internal/docno/docno.go`（新增）、`internal/decimal`（加 `IsMoney`）、`payment_list.html`、`payment_new.html`、`layout.html`、`main.go`

**L1 必须能讲**

1. **付款 ≠ 核销**：付款是"钱付出去了"，核销是"这笔钱用来结哪几张应付单"。现实里两者经常不同时发生（先付款、后对账），而且**一笔付款可以核销多张应付、一张应付也可以被多笔付款核销**——多对多必须用"分配明细表"表达，不能塞进一个字段。所以本轮只做登记，核销下一轮。
2. **未核销余额 = `amount - settled_amount`，现算不存字段**：存冗余字段就有两处不同步的风险（同"未结金额"的处理）。
3. **付款金额上限**：V1.0 不做预付款（手册明确排除），所以付款金额必须 ≤ 该供应商当前未结应付合计；否则会产生"多付给供应商的钱"，那需要"预付账款"科目才能表达，而本项目不做科目体系。
4. **"读数据库才能判断的规则"必须和写入同事务**：金额上限校验放在 `repo.CreatePayment` 的事务里做，不能在 service 里先查一遍再写——查完到写入之间别人可能核销了别的应付。
5. **金额比较交给数据库**：`COALESCE(SUM(amount - settled_amount), 0) >= ?` 在 SQL 里判，Go 只接收布尔值。用字符串比大小、或转 float 比较都会出问题。
6. **付款日期（业务日期）≠ 创建时间**：`paid_at` 是银行回单上的日期，`created_at` 是系统录入时间，两者可能差好几天，对账时用的是前者。

**L2 能改**

- 单号生成抽成 `internal/docno`：PO/PR/AP/PY 共用一套规则，避免"采购一套规则、财务另一套"。
- `decimal.IsMoney` 对应 DECIMAL(14,2)（最多 2 位小数），与价格/数量的正则分开维护。
- 财务这里加 service 层：因为有"格式校验 + 日期解析 + 金额规则"，不像库存查询那样纯读。
- 业务错误信息里带数据（如"当前未结应付合计 11.88"）可以直接展示给用户——它不泄露实现细节，反而是用户需要的信息。
- 供应商下拉数据在 purchase 和 finance 各有一份查询，属于可接受的重复（第三处使用再抽）。

**L3 知道有**

- `payments.status` 预留 1=有效 / 2=已撤销，本轮不会产生"已撤销"（撤销核销下一轮做）。
- 付款方式用 `VARCHAR(16)` 存字符串而不是 ENUM：加一种方式不需要 ALTER TABLE。

**自测题**

1. 为什么"付款"和"核销"要拆成两步？合成一步会失去什么能力？
2. 付款金额上限校验如果放在 service 里（先查后写），会有什么并发问题？
3. 为什么"未核销余额"不存字段？存了会带来什么具体风险？
4. 付款单的 `paid_at` 和 `created_at` 分别是什么？对账时该用哪个？
5. 如果允许付款金额大于未结应付，账务上需要引入什么概念？本项目为什么不做？

---

## 条目 13 · （待追加）

下一个任务完成后在这里追加，格式照抄条目 12：L1 / L2 / L3 / 自测题。
