-- =============================================================
-- 0001_init.sql —— 商品基础资料表
--
-- 迁移文件规则（重要）：
--   1. 命名 NNNN_描述.sql，编号递增，按顺序执行；
--   2. 已执行过的文件**永远不修改**，需要变动就新增 0002_xxx.sql。
--      原因：数据库结构是有历史的。改旧文件会让"新环境"和"已有数据的环境"
--      结构出现不可追溯的差异，出问题时无法判断到底哪一步不一样。
--
-- 执行方式（PowerShell，注意 --default-character-set=utf8mb4）：
--   $env:MYSQL_PWD='你的密码'
--   mysql --default-character-set=utf8mb4 -h 127.0.0.1 -u erp_a erp < migrations/0001_init.sql
--
-- 字段设计要点见行内注释；金额/数量一律 DECIMAL，绝不用 FLOAT。
-- =============================================================

CREATE TABLE IF NOT EXISTS products (
    -- 主键用 BIGINT UNSIGNED AUTO_INCREMENT：
    --   BIGINT 给足空间（INT 约 21 亿，商品+所有业务单据长期累计有可能耗尽）；
    --   UNSIGNED 是业务语义上"不会有负数 id"，同时把正向空间翻倍；
    --   自增主键在 InnoDB 中是顺序写入，避免随机主键导致的页分裂。
    id             BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',

    -- sku 是业务编码（人手输入/扫码），必须唯一。
    -- 唯一性由数据库的唯一索引兜底，不能只靠应用层查重：
    -- 并发下两个请求可能同时"查不到重"然后双双插入。
    sku            VARCHAR(32)      NOT NULL COMMENT '商品编码，业务唯一，如 SP-0001',

    name           VARCHAR(128)     NOT NULL COMMENT '商品名称',

    spec           VARCHAR(128)     NOT NULL DEFAULT '' COMMENT '规格型号，如 500ml/瓶',

    unit           VARCHAR(16)      NOT NULL COMMENT '计量单位：个/箱/千克/升',

    -- 分类 V1.0 先用文本，够用且不增加表；后续要支持分类树再拆成 categories 表。
    category       VARCHAR(64)      NOT NULL DEFAULT '' COMMENT '商品分类',

    -- 价格用 DECIMAL(12,4)：整数部分 8 位（最大约 9999 万），小数 4 位。
    -- 为什么 4 位小数：单价常有 0.0125 这种精度，2 位小数会直接丢失金额。
    -- 这是"默认/参考价"，真正成交价必须落在采购单/销售单的行上，不能回头改商品表。
    purchase_price DECIMAL(12,4)    NOT NULL DEFAULT 0.0000 COMMENT '默认采购价（参考值）',
    sale_price     DECIMAL(12,4)    NOT NULL DEFAULT 0.0000 COMMENT '默认销售价（参考值）',

    -- 数量用 DECIMAL(14,3)：称重类商品（千克/吨）需要 3 位小数；
    -- 安全库存低于该值时触发低库存提示。
    safety_stock   DECIMAL(14,3)    NOT NULL DEFAULT 0.000 COMMENT '安全库存，用于低库存提示',

    -- 停用而不是删除：商品一旦被历史单据引用，删掉就破坏追溯性。
    -- 用 TINYINT 存状态，1=启用 0=停用；单据选择商品时只查 status=1。
    status         TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',

    remark         VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '备注',

    -- 时间用 DATETIME 而不是 TIMESTAMP：
    --   TIMESTAMP 范围只到 2038 年且有隐式时区转换，DATETIME 无此限制。
    -- updated_at 借助 ON UPDATE CURRENT_TIMESTAMP 由数据库自动维护，
    -- 避免应用层忘记更新（应用层漏写这种 bug 极难发现）。
    created_at     DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at     DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',

    PRIMARY KEY (id),

    -- 唯一索引名以 uk_ 开头、普通索引以 idx_ 开头，出问题时一眼能认出约束类型。
    -- 排序规则沿用表的 utf8mb4_general_ci，即大小写不敏感：
    -- 'sp-0001' 与 'SP-0001' 视为同一个编码，符合"商品编码不该因大小写重复"的业务预期。
    UNIQUE KEY uk_products_sku (sku),

    -- (status, id) 复合索引：支撑"列出所有启用商品，按 id 排序"这个最常见的列表查询，
    -- 同时由于最左前缀，也能单独按 status 过滤。
    KEY idx_products_status_id (status, id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '商品基础资料';
