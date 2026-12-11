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

## 条目 6 · （待追加）

下一个任务完成后在这里追加，格式照抄条目 5：L1 / L2 / L3 / 自测题。
