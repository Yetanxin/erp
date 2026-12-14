-- =============================================================
-- seeds/sys_admin.sql —— 系统管理员（管理端唯一登录身份）
--
-- 账号：sysadmin
-- 密码：sys123456      ← 仅本地演示，正式部署必须修改
--
-- 这个账号登录的是【系统管理端 8081】，只能建账套/管理账套，
-- 不能访问任何业务单据；业务端（8080）要用账套内的操作员账号登录。
-- =============================================================

INSERT INTO sys_admin (username, password_hash, display_name, status)
VALUES ('sysadmin', '$2a$10$VNHASsr4DnDOMAAYXuc8bOaDmIa1q71G4qG0.eY8ls6noMkF6GF0q', '系统管理员', 1)
ON DUPLICATE KEY UPDATE display_name = VALUES(display_name), status = VALUES(status);
