-- =============================================================
-- migrations_sys/0001_init_sys.sql —— 系统管理库（erp_sys）初始化
--
-- 与 migrations/ 的区别：
--   migrations/     = 每个【账套】的业务库（erp、erp_set02 …）都要执行
--   migrations_sys/ = 【系统管理库】erp_sys，全平台只有一份
--
-- 谁在用：
--   系统管理端（8081）连 erp_sys：管理员登录、账套登记
--   业务端（8080）连某个账套库：商品/采购/库存/财务，以及【操作员】账号
--
-- 为什么管理端和业务端的账号体系分开：
--   系统管理员是"平台级"身份，负责建账套，不应该能直接翻某家公司的业务单据；
--   操作员是"账套级"身份，只在某个账套内有效。
--   两套账号物理隔离（不同库、不同表），比在一张表里靠 role 区分更不容易越权。
-- =============================================================

CREATE TABLE IF NOT EXISTS sys_admin (
    id            BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    username      VARCHAR(32)      NOT NULL COMMENT '登录名',
    password_hash VARCHAR(72)      NOT NULL COMMENT 'bcrypt 哈希',
    display_name  VARCHAR(64)      NOT NULL DEFAULT '' COMMENT '显示名',
    status        TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',
    created_at    DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uk_sys_admin_username (username)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '系统管理员（管理端登录身份）';

CREATE TABLE IF NOT EXISTS account_sets (
    id         BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    code       VARCHAR(32)      NOT NULL COMMENT '账套编码，如 set01',
    name       VARCHAR(64)      NOT NULL COMMENT '账套名称，如 演示公司A',
    -- 一账套一库：这里记录业务库名。物理隔离比"所有表加 set_id"更彻底，
    -- 备份/恢复/删除都能按账套粒度做（国内 ERP 的标准做法）。
    db_name    VARCHAR(64)      NOT NULL COMMENT '业务库名，如 erp_set01',
    status     TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',
    remark     VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '备注',
    created_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uk_account_sets_code (code),
    UNIQUE KEY uk_account_sets_db (db_name)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '账套登记';

CREATE TABLE IF NOT EXISTS sys_sessions (
    token      CHAR(64)         NOT NULL COMMENT '会话令牌（32 字节随机数 hex）',
    admin_id   BIGINT UNSIGNED  NOT NULL COMMENT '系统管理员 ID',
    expires_at DATETIME         NOT NULL COMMENT '过期时间',
    created_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (token),
    KEY idx_sys_sessions_admin (admin_id),
    KEY idx_sys_sessions_expires (expires_at)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '管理端会话';
