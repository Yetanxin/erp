-- =============================================================
-- seeds/admin_user.sql —— 初始管理员账号（演示用）
--
-- 账号：admin
-- 密码：admin123      ← 仅本地演示，正式部署必须立刻修改
--
-- 密码哈希由 bcrypt 生成（cost=10），无法从哈希反推原文；
-- 想换密码就重新生成一个哈希替换下面这一行。
-- 幂等：靠 username 唯一索引 + ON DUPLICATE KEY UPDATE，重复执行不会报错。
-- =============================================================

INSERT INTO users (username, password_hash, display_name, status)
VALUES ('admin', '$2a$10$QBfkv.pXmeyO/tmrVEHV1On7kVVoUv1tzl37.ubjZLQXKcagauC2K', '系统管理员', 1)
ON DUPLICATE KEY UPDATE display_name = VALUES(display_name), status = VALUES(status);
