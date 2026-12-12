# Linux 部署手册（Rocky Linux 9 / RHEL 系）

目标：把编译好的单一二进制放到服务器上，用 systemd 守护，配置通过环境变量注入。

> 本项目模板与静态资源用 `//go:embed` 编进二进制，**服务器上不需要任何 .html / .css 文件**。

## 0. 前置：拿到虚拟机 IP 并登录

```bash
ip addr show                # 找到 eth0/ens33 的 inet 地址，例如 192.168.56.10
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

## 2. 建库与应用账号

把 `deploy/bootstrap.sql` 里的 `CHANGE_ME` 换成真实密码，然后：

```bash
mysql -u root -p < bootstrap.sql
```

## 3. 导入表结构

把仓库里的 `migrations/` 拷到服务器（例如 `/root/migrations`），然后**按编号顺序**执行：

```bash
cd /root
for f in $(ls migrations/*.sql | sort); do
  echo "==> $f"
  mysql --default-character-set=utf8mb4 -u erp_a -p erp < "$f" || exit 1
done
```

可选演示数据：

```bash
mysql --default-character-set=utf8mb4 -u erp_a -p erp < seeds/admin_user.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp < seeds/demo_products.sql
mysql --default-character-set=utf8mb4 -u erp_a -p erp < seeds/demo_suppliers.sql
```

> 执行顺序很重要：`admin_user.sql` 需要 `users` 表已存在。

## 4. 交叉编译并上传

在 **Windows 开发机**上：

```powershell
$env:GOOS='linux'; $env:GOARCH='amd64'
go build -o bin/erp-server-linux-amd64 ./cmd/server
$env:GOOS=''; $env:GOARCH=''
scp bin/erp-server-linux-amd64 root@192.168.56.10:/tmp/erp-server
```

在服务器上：

```bash
useradd -r -s /sbin/nologin erp || true
install -m 0755 /tmp/erp-server /usr/local/bin/erp-server
mkdir -p /etc/erp
```

## 5. 写配置文件

```bash
cat > /etc/erp/erp.env <<'EOF'
PORT=8080
DB_DSN=erp_a:你的密码@tcp(127.0.0.1:3306)/erp?charset=utf8mb4&parseTime=true&loc=Local
EOF
chown root:erp /etc/erp/erp.env
chmod 0640 /etc/erp/erp.env
```

注意：DSN 里的 `&` 在 shell heredoc 中是安全的；但**不要**用 `export DB_DSN=...&...` 这种写法，`&` 会被当成后台执行。

## 6. 安装 systemd 单元并启动

```bash
cp deploy/erp.service /etc/systemd/system/erp.service
systemctl daemon-reload
systemctl enable --now erp
systemctl status erp --no-pager
```

看日志：

```bash
journalctl -u erp -f
```

## 7. 放行端口（两个都做）

```bash
# firewalld
firewall-cmd --permanent --add-port=8080/tcp
firewall-cmd --reload

# SELinux（Rocky 默认 enforcing）：允许 http 端口被监听
# 本项目是普通网络服务、非 httpd，若仅用 curl 访问，通常只需防火墙；
# 如果之后要用 nginx 反代，再执行：
# setsebool -P httpd_can_network_connect 1
getenforce
```

## 8. 验证

```powershell
curl.exe http://192.168.56.10:8080/healthz     # 期望 200 ok
start http://192.168.56.10:8080/                # 浏览器打开登录页
```

用 `admin / admin123` 登录，然后走一遍：商品 → 供应商 → 采购订单 → 审核 → 入库 → 应付 → 付款 → 核销。

## 9. 备份与恢复（运维必备）

```bash
# 备份（每天跑，或写成 cron）
mysqldump --single-transaction --default-character-set=utf8mb4 \
  -u erp_a -p erp > /var/backups/erp_$(date +%F).sql

# 恢复
mysql --default-character-set=utf8mb4 -u erp_a -p erp < /var/backups/erp_2026-12-12.sql
```

`--single-transaction`：对 InnoDB 做一致性快照，不会锁表。

## 常见故障对照

| 现象 | 原因 | 处理 |
|---|---|---|
| `status=203/EXEC` 或 Permission denied | 二进制放在 /opt 下且 SELinux 标签不对 | 放到 `/usr/local/bin`（bin_t），或 `chcon -t bin_t /opt/erp/erp-server` |
| 服务启动后立刻退出，日志 `初始化数据库失败` | DSN 密码错 / 账号不存在 / 库名错 | 先 `mysql -u erp_a -p erp -e 'select 1'` 手工验证 |
| `Error 1045 Access denied` | 账号只授权了 `localhost`，却用 IP 连接 | 本项目同机部署，DSN 用 `127.0.0.1`；远程连接需另建 `'user'@'%'` |
| 中文乱码 | 建库时没指定 utf8mb4，或导入时没加 `--default-character-set` | 重建库并加 `--default-character-set=utf8mb4` |
| 浏览器访问不通，服务器上 curl 正常 | 防火墙未放行 8080 | `firewall-cmd --permanent --add-port=8080/tcp` 后 reload |
