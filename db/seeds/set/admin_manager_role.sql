-- =============================================================
-- seeds/set/admin_manager_role.sql —— 给默认管理员 admin 赋予「账套主管」角色
--
-- 为什么必须在导入 admin_user.sql 之后执行：
--   业务端的菜单与接口按"用户→角色→功能点"鉴权。
--   如果 admin 没有任何角色，登录后权限集为空：所有菜单隐藏、所有页面 403。
--
-- 幂等：user_roles 主键是 (user_id, role_id)，重复执行不会报错。
-- =============================================================

INSERT IGNORE INTO user_roles (user_id, role_id)
SELECT u.id, r.id
FROM users u
JOIN roles r ON r.code = 'manager'
WHERE u.username = 'admin';
