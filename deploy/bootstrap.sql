-- =============================================================
-- deploy/bootstrap.sql —— 服务器上初始化数据库与账号（用 root 执行一次）
--
-- 用法：
--   mysql -u root -p < bootstrap.sql
--   执行前把 CHANGE_ME 换成真实密码（并与 /etc/erp/erp.env 里的 SYS_DSN 保持一致）
--
-- 只建【系统库】erp_sys（系统管理员、账套登记、管理端会话）。
-- 业务账套库不在这里建：启动后登录系统管理端（8081）新建账套，
-- 会自动 CREATE DATABASE erp_<编码> 并执行账套库迁移、初始化操作员。
--
-- 应用账号 erp_a 的授权：
--   erp_sys.*      系统库
--   `erp\_%`.*     所有账套库（新建账套会建 erp_<编码> 库）
-- =============================================================

-- 库级字符集必须显式指定：MySQL 5.7 服务端默认 latin1，
-- 不指定会出现中文乱码（8.0 默认 utf8mb4，指定也无害）。
CREATE DATABASE IF NOT EXISTS erp_sys
  DEFAULT CHARACTER SET utf8mb4
  COLLATE utf8mb4_general_ci;

-- 应用账号：不使用 root 跑应用。
--
-- 为什么显式指定 mysql_native_password：
--   MySQL 8 默认使用 caching_sha2_password，Go 驱动虽然支持，
--   但在"无 TLS 的 TCP 连接"下需要额外的公钥交换步骤，容易踩坑；
--   mysql_native_password 兼容性最好。
--   如果用的是 MariaDB，请把这一行改成：
--     CREATE USER IF NOT EXISTS 'erp_a'@'localhost' IDENTIFIED BY 'CHANGE_ME';
CREATE USER IF NOT EXISTS 'erp_a'@'localhost'
  IDENTIFIED WITH mysql_native_password BY 'CHANGE_ME';

GRANT ALL PRIVILEGES ON erp_sys.* TO 'erp_a'@'localhost';

-- 新建账套需要整条 erp_ 前缀的库权限（编码 a11 → 库名 erp_a11）。
-- `erp\_%` 里 \_ 是字面下划线，% 是通配；只授 erp_sys.* 会导致 Error 1044。
GRANT ALL PRIVILEGES ON `erp\_%`.* TO 'erp_a'@'localhost';

FLUSH PRIVILEGES;
