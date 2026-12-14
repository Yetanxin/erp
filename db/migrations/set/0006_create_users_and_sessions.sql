-- =============================================================
-- 0006_create_users_and_sessions.sql —— 用户与会话
--
-- 这一步引入"人"的概念：
--   users     —— 谁能登录
--   sessions  —— 谁现在登录着（服务端会话）
--
-- 为什么用服务端会话表，而不是把 user_id 签在 Cookie 里（JWT 那类做法）：
--   1. 可以"立即踢人"：用户被停用/改密后，删掉会话行即刻失效；
--      Cookie 签名方案只能等它自然过期。
--   2. 会话内容不离开服务器，客户端只有一个随机串，泄露风险更小。
--   代价是每次请求多一次数据库查询（按主键查，很便宜）。
-- =============================================================

CREATE TABLE IF NOT EXISTS users (
    id            BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',

    -- 登录名，业务唯一。
    username      VARCHAR(32)      NOT NULL COMMENT '登录名',

    -- bcrypt 输出固定 60 字符（$2a$10$ + 53）。留 72 给未来换算法（如 argon2 更长）。
    -- 绝不存明文或 MD5/SHA256：快速哈希可被彩虹表/GPU 暴力破解。
    password_hash VARCHAR(72)      NOT NULL COMMENT 'bcrypt 密码哈希',

    display_name  VARCHAR(64)      NOT NULL DEFAULT '' COMMENT '显示名（界面展示用）',

    -- 停用而不是删除：操作日志、单据的 created_by 都要能追溯到人。
    status        TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',

    created_at    DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at    DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',

    PRIMARY KEY (id),
    UNIQUE KEY uk_users_username (username)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '用户';

CREATE TABLE IF NOT EXISTS sessions (
    -- token 直接做主键：查询永远是"按 token 精确命中"，
    -- CHAR(64) 存 32 字节随机数的十六进制表示，长度固定。
    token      CHAR(64)         NOT NULL COMMENT '会话令牌（32 字节随机数的 hex）',

    user_id    BIGINT UNSIGNED  NOT NULL COMMENT '所属用户',

    -- 到期时间由服务端决定。客户端拿到的 Cookie 只是携带 token，
    -- 真正的过期判断必须在服务端做（客户端时间可以被改）。
    expires_at DATETIME         NOT NULL COMMENT '过期时间',

    created_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',

    PRIMARY KEY (token),
    KEY idx_sessions_user (user_id),
    KEY idx_sessions_expires (expires_at)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '登录会话';
