# Linux 部署手册（Rocky Linux 9 / RHEL 系）

目标：把两个 Go 二进制部署到服务器，用 systemd 守护，配置通过环境变量注入。

> 模板与静态资源用 `//go:embed` 编进二进制，**服务器上不需要任何 .html / .css / .sql 文件**（SQL 只在部署阶段导入一次）。

## 架构：两个进程、两个库

| 服务 | 二进制 | 端口 | 连的库 | 登录身份 |
|---|---|---|---|---|
| 业务端 | `erp-server` | 8080 | 账套库（形如 `erp_<编码>`） | 操作员（账套内 `users`） |
| 系统管理 | `erp-admin` | 8081 | 系统库 `erp_sys` | 系统管理员（`sys_admin`） |

- 两个进程**共享同一份代码与同一个 MySQL，但互不调用**（不是微服务）。管理面建账套/改权限不需要停业务。
- 一账套一库：`erp_sys.account_sets` 记录账套，业务库名形如 `erp_<编码>`。
- 管理端"新建账套"会自动 `CREATE DATABASE erp_<编码>` → 执行 `db/migrations/set/*.sql` → 创建操作员 `admin/admin123` 并赋「账套主管」角色 → 登记到 `account_sets`。
- 本项目早期是「单服务单库」版本（固定连 `erp`），现已统一为「系统库 + 管理端新建账套」；旧单库不再保留，也不再提供手工升级，重建账套即可。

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

- `erp_sys` —— 系统管理库（管理员、账套登记、管理端会话）
- 应用账号 `erp_a`，授权 `erp_sys.*` 与 **`erp\_%`.\***（所有账套库前缀）

> 为什么必须授 `erp\_%`：管理端"新建账套"会执行 `CREATE DATABASE erp_<编码>`，缺这条授权会出现
> `Error 1044 Access denied ... to database 'erp_xxx'`。

## 3. 导入系统库表结构与种子

把仓库里的 `db/` 拷到服务器（例如 `/root/erp-db/db`），只需要执行系统库部分：

```bash
cd /root/erp-db
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < db/migrations/sys/0001_init_sys.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys < db/seeds/sys/sys_admin.sql
```

账套库的迁移与初始化**不需要手工执行**：登录管理端（8081）新建账套时，会自动创建 `erp_<编码>` 库、按顺序执行 `db/migrations/set/*.sql`、创建操作员 `admin / admin123` 并赋「账套主管」角色、登记到 `account_sets`。

> 可选：如果某个账套需要演示主数据（商品/供应商），可以对该账套库单独导入（`erp_set01` 换成实际库名）：
> ```bash
> mysql --default-character-set=utf8mb4 -u erp_a -p erp_set01 < db/seeds/set/demo_products.sql
> mysql --default-character-set=utf8mb4 -u erp_a -p erp_set01 < db/seeds/set/demo_suppliers.sql
> ```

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
SYS_DSN=erp_a:你的密码@tcp(127.0.0.1:3306)/erp_sys?charset=utf8mb4&parseTime=true&loc=Local
EOF
chown root:erp /etc/erp/erp.env
chmod 0640 /etc/erp/erp.env
```

要点：

- 两个服务都只依赖 `SYS_DSN`：业务端启动时连系统库、账套列表/校验都来自它，登录后再选账套；管理端用它做账套管理；
- 不再需要 `DB_DSN`（早期单库版遗留，已移除）；
- DSN 里的 `&` 在 heredoc 里是安全的，但**不要**写成 `export SYS_DSN=...&...`（`&` 会被当后台执行）。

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

浏览器（第一次先建账套，再进业务端）：

1. 管理端 <http://192.168.56.10:8081/> → `sysadmin / sys123456` 登录 → 「账套管理」→ 新建第一个账套（如编码 `set01`，名称随意）
   → 应提示成功；`erp_set01` 库自动建出 19 张表并登记到 `account_sets`。
2. 业务端 <http://192.168.56.10:8080/> → 账套选刚建的 `erp_set01` → 该账套操作员 `admin / admin123` 登录
   → 进入商品页（空账套，可导入演示主数据或直接建档）。

> 如果新建账套报 `Error 1044`，回到第 2 步检查 `erp\_%` 授权。

## 9. 备份与恢复

系统库与**所有账套库**要成对备份（`erp_sys.account_sets` 指向各账套库）：

```bash
mkdir -p /var/backups/erp
mysqldump --single-transaction --default-character-set=utf8mb4 \
  -u erp_a -p erp_sys > /var/backups/erp/erp_sys_$(date +%F).sql

# 每个账套库（库名形如 erp_<编码>）各备份一份，例如 erp_set01
mysqldump --single-transaction --default-character-set=utf8mb4 \
  -u erp_a -p erp_set01 > /var/backups/erp/erp_set01_$(date +%F).sql
```

恢复（顺序：先系统库，再账套库）：

```bash
mysql --default-character-set=utf8mb4 -u erp_a -p erp_sys    < /var/backups/erp/erp_sys_2026-12-15.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp_set01  < /var/backups/erp/erp_set01_2026-12-15.sql
```

`--single-transaction`：对 InnoDB 做一致性快照，不锁表。

也可以写成 cron（每天凌晨 2 点）：

```cron
0 2 * * * /usr/bin/mysqldump --single-transaction --default-character-set=utf8mb4 -u erp_a -pPASSWORD erp_sys > /var/backups/erp/erp_sys_$(date +\%F).sql
0 2 * * * /usr/bin/mysqldump --single-transaction --default-character-set=utf8mb4 -u erp_a -pPASSWORD erp_set01 > /var/backups/erp/erp_set01_$(date +\%F).sql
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
| 业务端/管理端启动即退出，日志 `初始化系统库失败` | 未建 `erp_sys`，或 `SYS_DSN` 未配置/错误 | 按第 2、5 步补齐；`mysql -u erp_a -p erp_sys -e 'select 1'` 手工验证 |
| 业务端登录页显示"还没有可用账套" | 还没有建过账套 | 登录管理端（8081）新建账套 |
| 登录后菜单全空 / 全 403 | 操作员没分配角色 | 在管理端给该用户分配角色 |
| 新建账套报 `Error 1044 ... to database 'erp_xxx'` | 应用账号只有 `erp_sys.*` 授权，缺 `erp_%` | `GRANT ALL PRIVILEGES ON \`erp\\_%\`.* TO 'erp_a'@'localhost';` |
| `Error 1045 Access denied` | 账号只授权 `localhost`，却用 IP 连接 | 同机部署 DSN 用 `127.0.0.1`；远程连接需另建 `'user'@'%'` |
| 中文乱码 | 建库没指定 utf8mb4，或导入没加 `--default-character-set=utf8mb4` | 重建库并补参数 |
| 浏览器访问不通，服务器上 curl 正常 | 防火墙没放行 8080/8081 | `firewall-cmd --permanent --add-port=8080/tcp --add-port=8081/tcp` 后 reload |
| 管理端 8081 连不上但 8080 正常 | `erp-admin.service` 没启动 | `systemctl status erp-admin` / `journalctl -u erp-admin -n 30` |
