-- =============================================================
-- migrations/0009_create_roles_permissions.sql —— 账套内的权限框架
--
-- 作用范围：**每个账套的业务库**（erp、erp_set02 …），需要逐个账套执行。
--
-- 权限模型是标准 RBAC：
--   用户 --(user_roles)-- 角色 --(role_permissions)-- 功能点
--   功能点在 permissions 表里是"码"（如 supply.purchase_order），
--   界面上按 module 分三组展示：基本信息 / 供应链 / 财务。
--
-- 为什么权限做成"码"而不是"三个布尔列"：
--   加一个页面只需插入一行权限码，不用改表结构；
--   而且后端中间件可以直接按码校验（requirePerm("finance.payment")），
--   菜单隐藏只是体验，真正拦得住的是后端。
-- =============================================================

CREATE TABLE IF NOT EXISTS roles (
    id         BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    code       VARCHAR(32)      NOT NULL COMMENT '角色编码，如 manager / operator',
    name       VARCHAR(64)      NOT NULL COMMENT '角色名称',
    -- 内置角色不允许删除：账套主管是兜底身份，删了会没人能管这个账套
    is_builtin TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '1=内置角色（不可删除）',
    status     TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',
    created_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uk_roles_code (code)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '角色';

CREATE TABLE IF NOT EXISTS permissions (
    id     BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
    code   VARCHAR(64)     NOT NULL COMMENT '权限码，如 supply.purchase_order',
    name   VARCHAR(64)     NOT NULL COMMENT '展示名，如 采购订单',
    module VARCHAR(32)     NOT NULL COMMENT '分组：basic / supply / finance',
    sort   INT             NOT NULL DEFAULT 0 COMMENT '组内排序',
    PRIMARY KEY (id),
    UNIQUE KEY uk_permissions_code (code)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '功能点（权限码）';

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id       BIGINT UNSIGNED NOT NULL,
    permission_id BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (role_id, permission_id),
    KEY idx_rp_permission (permission_id),
    CONSTRAINT fk_rp_role FOREIGN KEY (role_id) REFERENCES roles (id) ON DELETE CASCADE,
    CONSTRAINT fk_rp_permission FOREIGN KEY (permission_id) REFERENCES permissions (id) ON DELETE CASCADE
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '角色-功能点';

CREATE TABLE IF NOT EXISTS user_roles (
    user_id BIGINT UNSIGNED NOT NULL,
    role_id BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (user_id, role_id),
    KEY idx_ur_role (role_id),
    CONSTRAINT fk_ur_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT fk_ur_role FOREIGN KEY (role_id) REFERENCES roles (id) ON DELETE CASCADE
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '用户-角色';

-- ---- 功能点种子（可重复执行）----
INSERT INTO permissions (code, name, module, sort) VALUES
  ('basic.product',        '商品管理',   'basic',   10),
  ('basic.supplier',       '供应商',     'basic',   20),
  ('supply.purchase_order','采购订单',   'supply',  10),
  ('supply.receipt',       '采购入库',   'supply',  20),
  ('supply.inventory',     '库存查询',   'supply',  30),
  ('finance.payable',      '应付账款',   'finance', 10),
  ('finance.payment',      '付款单',     'finance', 20),
  ('finance.write_off',    '核销',       'finance', 30)
ON DUPLICATE KEY UPDATE name = VALUES(name), module = VALUES(module), sort = VALUES(sort);

-- ---- 内置角色（可重复执行）----
INSERT INTO roles (code, name, is_builtin, status) VALUES
  ('manager',  '账套主管', 1, 1),
  ('operator', '普通用户', 1, 1)
ON DUPLICATE KEY UPDATE name = VALUES(name), is_builtin = 1;

-- ---- 账套主管默认全选；普通用户默认空（由管理员单独勾选）----
INSERT IGNORE INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r CROSS JOIN permissions p WHERE r.code = 'manager';
