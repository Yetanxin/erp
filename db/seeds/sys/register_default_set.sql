-- =============================================================
-- seeds/sys/register_default_set.sql —— 把默认账套 erp 登记到系统库
--
-- 用途：
--   业务端（8080）配置 SYS_DSN 后，登录页从 erp_sys.account_sets 读取可选账套。
--   如果不登记，登录页的账套下拉为空，业务端无法登录。
--
-- 幂等：靠 code / db_name 唯一索引 + ON DUPLICATE KEY UPDATE。
-- =============================================================

INSERT INTO account_sets (code, name, db_name, remark, status)
VALUES ('set01', '默认账套', 'erp', '初始账套', 1)
ON DUPLICATE KEY UPDATE
  name   = VALUES(name),
  remark = VALUES(remark);
