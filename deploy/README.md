# Linux 部署手册（Rocky Linux 9 / RHEL 系）

目标：把两个 Go 二进制部署到服务器，用 systemd 守护，配置通过环境变量注入。

> 模板与静态资源用 `//go:embed` 编进二进制，**服务器上不需要任何 .html / .css / .sql 文件**（SQL 只在部署阶段导入一次）。

## 架构：两个进程、两个库

| 服务 | 二进制 | 端口 | 连的库 | 登录身份 |
|---|---|---|---|---|
| 业务端 | `erp-server` | 8080 | 账套库（`erp` / `erp_setXX`） | 操作员（账套内 `users`） |
| 系统管理 | `erp-admin` | 8081 | 系统库 `erp_sys` | 系统管理员（`sys_admin`） |

- 两个进程**共享同一份代码与同一个 MySQL，但互不调用**（不是微服务）。管理面建账套/改权限不需要停业务。
- 一账套一库：`erp_sys.account_sets` 记录账套，业务库名形如 `erp_<编码>`。
- 管理端"新建账套"会自动 `CREATE DATABASE erp_<编码>` → 执行 `db/migrations/set/*.sql` → 创建操作员 `admin/admin123` 并赋「账套主管」角色 → 登记到 `account_sets`。

## 0. 前置：拿到虚拟机 IP 并登录

```bash
ip addr show                # 找到 ens33 的 inet 地址，例如 192.168.56.10
```

在 Windows 上：

```powershell
ssh root@192.168.56.10
```

## 1. 安装 MySQL（或 MariaDB）

Rocky 9：

```bash
dnf install -y mysql-server
systemctl enable --now mysqld
mysql_secure_installation      # 设置 root 密码、移除匿名用户（按提示操作）
```

如果 `mysql-server` 装不上（部分源只有 MariaDB）：

```bash
dnf install -y mariadb-server
systemctl enable --now mariadb
mysql_secure_installation
```

## 2. 建库与应用账号（root 执行一次）

编辑 `deploy/bootstrap.sql`，把 `CHANGE_ME` 换成真实密码，然后：

```bash
mysql -u root -p < bootstrap.sql
```

它会创建：

- `erp` —— 默认账套库
- `erp_sys` —— 系统管理库（管理员、账套登记）
- 应用账号 `erp_a`，授权 `erp.*`、`erp_sys.*`、**`erp\_%`.\***（所有账套库前缀）

> 为什么必须授 `erp\_%`：管理端"新建账套"会执行 `CREATE DATABASE erp_<编码>`，只授 `erp.*` 会出现
> `Error 1044 Access denied ... to database 'erp_xxx'`。

## 3. 导入表结构与初始数据

把仓库里的 `db/` 拷到服务器（例如 `/root/erp-db/db`），**按下面顺序**执行（DBA 账号或 `erp_a` 均可）。

### 3.1 全新安装（空库）

```bash
cd /root/erp-db
for f in db/migrations/set/*.sql; do
  echo "==> $f"
  mysql --default-character-set=utf8mb4 -u erp_a -p erp < "$f" || exit 1
done

for f in db/migrations/sys/*.sql; do
  echo "==> $f"
  mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < "$f" || exit 1
done

# 系统库：系统管理员 + 登记默认账套（必须做，否则业务端登录页没有账套可选）
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < db/seeds/sys/sys_admin.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < db/seeds/sys/register_default_set.sql

# 账套库：操作员账号 + 赋「账套主管」角色（必须做，否则登录后没有任何权限）
mysql --default-character-set=utf8mb4 -u erp_a -p erp < db/seeds/set/admin_user.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp < db/seeds/set/admin_manager_role.sql

# 可选演示主数据
mysql --default-character-set=utf8mb4 -u erp_a -p erp < db/seeds/set/demo_products.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp < db/seeds/set/demo_suppliers.sql
```

> 顺序很重要：
> - `admin_user.sql` 依赖 `users` 表（0006）；
> - `admin_manager_role.sql` 依赖 `roles` 表（0009）和 `admin` 用户；
> - `register_default_set.sql` 依赖 `account_sets` 表（sys 0001）。

### 3.2 从旧版升级（已用 0001~0008 部署过）

旧版的 `erp` 已经有了业务表和业务数据，**不要重跑 0001~0008**。只需要补齐：

```bash
# 1) 系统库（root 执行一次）
mysql -u root -p -e "CREATE DATABASE IF NOT EXISTS erp_sys DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci; GRANT ALL PRIVILEGES ON erp_sys.* TO 'erp_a'@'localhost'; GRANT ALL PRIVILEGES ON \`erp\\_%\`.* TO 'erp_a'@'localhost'; FLUSH PRIVILEGES;"

# 2) 系统库表 + 种子
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < db/migrations/sys/0001_init_sys.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < db/seeds/sys/sys_admin.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < db/seeds/sys/register_default_set.sql

# 3) 账套库补 0009（角色/功能点）+ 给 admin 赋角色
mysql --default-character-set=utf8mb4 -u erp_a -p erp < db/migrations/set/0009_create_roles_permissions.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp < db/seeds/set/admin_manager_role.sql
```

## 4. 交叉编译并上传（Windows 开发机）

```powershell
$env:GOOS='linux'; $env:GOARCH='amd64'
go build -o bin/erp-server-linux-amd64 ./cmd/server
go build -o bin/erp-admin-linux-amd64  ./cmd/admin
$env:GOOS=''; $env:GOARCH=''

scp bin/erp-server-linux-amd64 bin/erp-admin-linux-amd64 root@192.168.56.10:/tmp/
```

服务器上安装：

```bash
useradd -r -s /sbin/nologin erp || true
install -m 0755 /tmp/erp-server-linux-amd64 /usr/local/bin/erp-server
install -m 0755 /tmp/erp-admin-linux-amd64  /usr/local/bin/erp-admin
mkdir -p /etc/erp
```

## 5. 写配置文件（两个服务共用一份）

```bash
cat > /etc/erp/erp.env <<'EOF'
PORT=8080
ADMIN_PORT=8081
DB_DSN=erp_a:你的密码@tcp(127.0.0.1:3306)/erp?charset=utf8mb4&parseTime=true&loc=Local
SYS_DSN=erp_a:你的密码@tcp(127.0.0.1:3306)/erp_sys?charset=utf8mb4&parseTime=true&loc=Local
EOF
chown root:erp /etc/erp/erp.env
chmod 0640 /etc/erp/erp.env
```

要点：

- 两个服务都读同一份 `erp.env`：业务端用 `DB_DSN`/`SYS_DSN`（有 SYS_DSN 才能"登录选账套"），管理端只用 `SYS_DSN`；
- `SYS_DSN` 可选：**不配时业务端退化成单账套**（只有 `DB_DSN` 指向的那个）；配了才会出现账套下拉；
- DSN 里的 `&` 在 heredoc 里是安全的，但**不要**写成 `export DB_DSN=...&...`（`&` 会被当后台执行）。

## 6. 安装两个 systemd 单元并启动

```bash
cp deploy/erp.service deploy/erp-admin.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now erp erp-admin
systemctl status erp erp-admin --no-pager
```

看日志：

```bash
journalctl -u erp -f
journalctl -u erp-admin -f
```

两个服务都是 `Restart=on-failure`、`RestartSec=3s`，崩溃后自动拉起。

## 7. 放行端口（两个都要）

```bash
firewall-cmd --permanent --add-port=8080/tcp --add-port=8081/tcp
firewall-cmd --reload
firewall-cmd --list-ports
```

- SELinux（Rocky 默认 enforcing）：二进制放 `/usr/local/bin`（标签 `bin_t`）可直接执行；放 `/opt` 等目录需要 `chcon -t bin_t`；
- 如果之后用 nginx 反代再开 `setsebool -P httpd_can_network_connect 1`。

## 8. 验证

```powershell
curl.exe http://192.168.56.10:8080/healthz     # 期望 200 ok
curl.exe http://192.168.56.10:8081/healthz     # 期望 200 ok
```

浏览器：

| 地址 | 账号 | 内容 |
|---|---|---|
| <http://192.168.56.10:8080/> | 账套「默认账套」+ `admin` / `admin123` | 业务端：采购→入库→应付→付款→核销 |
| <http://192.168.56.10:8081/> | `sysadmin` / `sys123456` | 管理端：账套管理 → 操作员 / 角色与权限 |

管理端验证建账套：进入「账套管理」→ 新建账套 `set02`（名称随意）→ 应提示成功，并可在列表看到；
`erp_set02` 库应自动建出 19 张表。如果报 1044，回到第 2 步检查 `erp\_%` 授权。

## 9. 备份与恢复

两个库要**成对备份**（`erp_sys` 里的 `account_sets` 指向各账套库）：

```bash
mkdir -p /var/backups/erp
mysqldump --single-transaction --default-character-set=utf8mb4 \
  -u erp_a -p erp_sys > /var/backups/erp/erp_sys_$(date +%F).sql
mysqldump --single-transaction --default-character-set=utf8mb4 \
  -u erp_a -p erp > /var/backups/erp/erp_$(date +%F).sql

# 如果还建过其他账套，例如 erp_set02：
mysqldump --single-transaction --default-character-set=utf8mb4 \
  -u erp_a -p erp_set02 > /var/backups/erp/erp_set02_$(date +%F).sql
```

恢复（顺序：先系统库，再业务库）：

```bash
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < /var/backups/erp/erp_sys_2026-12-15.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp     < /var/backups/erp/erp_2026-12-15.sql
```

`--single-transaction`：对 InnoDB 做一致性快照，不锁表。

也可以写成 cron（每天凌晨 2 点）：

```cron
0 2 * * * /usr/bin/mysqldump --single-transaction --default-character-set=utf8mb4 -u erp_a -pPASSWORD erp_sys > /var/backups/erp/erp_sys_$(date +\%F).sql
0 2 * * * /usr/bin/mysqldump --single-transaction --default-character-set=utf8mb4 -u erp_a -pPASSWORD erp > /var/backups/erp/erp_$(date +\%F).sql
```

> 生产环境不要用 `-pPASSWORD` 明文（会出现在 `ps`），改用 `~/.my.cnf` 或 `--login-path`。

## 10. 启停脚本（可选）

仓库里的 `scripts/start-linux.sh` 对两个服务一起生效（它会读取 `/etc/erp/erp.env` 的 `PORT` 与 `ADMIN_PORT`）：

```bash
sudo ./scripts/start-linux.sh            # 启动两个服务
sudo ./scripts/start-linux.sh --restart  # 重启两个服务
./scripts/start-linux.sh --status        # 查看两个服务状态 + 健康检查
sudo ./scripts/start-linux.sh --stop     # 停止两个服务
```

## 常见故障对照

| 现象 | 原因 | 处理 |
|---|---|---|
| `status=203/EXEC` 或 Permission denied | 二进制放 `/opt` 下且 SELinux 标签不对 | 放 `/usr/local/bin`（`bin_t`），或 `chcon -t bin_t /opt/erp/erp-server` |
| 业务端启动即退出，日志 `初始化数据库失败` | `DB_DSN` 密码错 / 账号不存在 / 库名错 | `mysql -u erp_a -p erp -e 'select 1'` 手工验证 |
| 管理端启动即退出，日志 `初始化系统库失败` | 未建 `erp_sys`，或 `SYS_DSN` 未配置/错误 | 按第 2、5 步补齐 |
| 业务端登录页账套下拉为空 | `erp_sys.account_sets` 没有启用账套 | 执行 `db/seeds/sys/register_default_set.sql` |
| 登录后菜单全空 / 全 403 | 操作员没分配角色，或账套库没执行 `0009` | 给用户赋角色（管理端「操作员」或 `admin_manager_role.sql`） |
| 新建账套报 `Error 1044 ... to database 'erp_xxx'` | 应用账号只有 `erp.*` 授权 | `GRANT ALL PRIVILEGES ON \`erp\\_%\`.* TO 'erp_a'@'localhost';` |
| `Error 1045 Access denied` | 账号只授权 `localhost`，却用 IP 连接 | 同机部署 DSN 用 `127.0.0.1`；远程连接需另建 `'user'@'%'` |
| 中文乱码 | 建库没指定 utf8mb4，或导入没加 `--default-character-set=utf8mb4` | 重建库并补参数 |
| 浏览器访问不通，服务器上 curl 正常 | 防火墙没放行 8080/8081 | `firewall-cmd --permanent --add-port=8080/tcp --add-port=8081/tcp` 后 reload |
| 管理端 8081 连不上但 8080 正常 | `erp-admin.service` 没启动 | `systemctl status erp-admin` / `journalctl -u erp-admin -n 30` |
