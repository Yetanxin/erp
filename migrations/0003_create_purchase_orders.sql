-- =============================================================
-- 0003_create_purchase_orders.sql —— 采购订单（主表 + 明细 + 单号序号）
--
-- 三张表一起建，因为它们是同一个业务对象的不同部分：
--   doc_no_seq            —— 单据号计数器（按"单据类型 + 日期"分段）
--   purchase_orders       —— 单据主表（表头）
--   purchase_order_items  —— 单据明细（行）
--
-- 关键设计说明见各字段注释。
-- =============================================================

-- -------------------------------------------------------------
-- 单据号序号表
--
-- 为什么不用 "查当天最大单号 + 1" 的做法？
-- 因为那条 SELECT 和后面的 INSERT 之间没有任何锁，两个并发请求会读到同一个最大值，
-- 然后生成两个相同的单号（靠唯一索引只能"发现错误"，不能"避免并发"）。
-- 这里用"每天一行计数器"，靠 UPDATE 的行锁把并发请求串行化，
-- 既保证不重号，又不需要全表扫描。
--
-- doc_type 预留给销售订单（SO），避免以后再加一张一模一样的表。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS doc_no_seq (
    doc_type VARCHAR(16)  NOT NULL COMMENT '单据类型：PO=采购订单，SO=销售订单',
    biz_date DATE         NOT NULL COMMENT '业务日期（按天分段编号）',
    seq      INT UNSIGNED NOT NULL COMMENT '当天已分配的最大序号',
    PRIMARY KEY (doc_type, biz_date)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '单据号序号表';

-- -------------------------------------------------------------
-- 采购订单主表（表头）
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS purchase_orders (
    id           BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',

    -- 单号格式 PO20261211-0001：PO + 业务日期 + 当天序号。
    -- 单号是业务主键（人会拿它去对账、打电话催货），必须唯一；
    -- id 只是数据库主键，两者不能混用——单号将来可能被要求"可自定义规则"。
    order_no     VARCHAR(32)      NOT NULL COMMENT '采购单号，如 PO20261211-0001',

    supplier_id  BIGINT UNSIGNED  NOT NULL COMMENT '供应商 ID',

    -- 状态机：0 草稿 → 1 已审核 → 2 已完成（入库完成）；3 已取消。
    -- 用数字而不是 ENUM：ENUM 改值时需要 ALTER TABLE，数字状态在应用层映射更灵活。
    status       TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0=草稿 1=已审核 2=已完成 3=已取消',

    -- 合计金额由明细汇总而来（后端算），不接受客户端提交的值。
    -- DECIMAL(14,2)：单据金额精确到分；12 位整数足够中小企业使用。
    total_amount DECIMAL(14,2)    NOT NULL DEFAULT 0.00 COMMENT '合计金额（由明细汇总）',

    remark       VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '备注',

    -- 登录/权限还没做，先固定 'system'，但字段现在就留好，
    -- 以后接上会话只需要把值换成当前用户，不用改表结构。
    created_by   VARCHAR(64)      NOT NULL DEFAULT 'system' COMMENT '创建人',

    created_at   DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at   DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',

    PRIMARY KEY (id),
    UNIQUE KEY uk_po_order_no (order_no),
    KEY idx_po_status_id (status, id),
    KEY idx_po_supplier (supplier_id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '采购订单主表';

-- -------------------------------------------------------------
-- 采购订单明细（行）
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS purchase_order_items (
    id           BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    order_id     BIGINT UNSIGNED  NOT NULL COMMENT '所属采购订单 ID',
    line_no      INT UNSIGNED     NOT NULL COMMENT '行号，从 1 开始，用于显示排序',

    product_id   BIGINT UNSIGNED  NOT NULL COMMENT '商品 ID（指向主数据）',

    -- 以下四列是"下单那一刻的快照"，不是冗余设计的失误，而是 ERP 的硬需求：
    -- 商品后来改名、改规格、改用单位后，历史单据必须保持原样，
    -- 否则三个月前的订单打印出来和当初签字的那份不一样，对账就无从谈起。
    product_sku  VARCHAR(32)      NOT NULL COMMENT '下单时的商品编码（快照）',
    product_name VARCHAR(128)     NOT NULL COMMENT '下单时的商品名称（快照）',
    unit         VARCHAR(16)      NOT NULL COMMENT '下单时的计量单位（快照）',

    -- 数量 3 位小数（称重类商品），单价 4 位小数（精细单价），行金额精确到分。
    quantity     DECIMAL(14,3)    NOT NULL COMMENT '数量',
    unit_price   DECIMAL(12,4)    NOT NULL COMMENT '单价',
    amount       DECIMAL(14,2)    NOT NULL COMMENT '行金额 = quantity * unit_price，四舍五入到分',

    PRIMARY KEY (id),
    -- 同一单据内行号唯一，防止并发写入时出现两行相同行号。
    UNIQUE KEY uk_poi_order_line (order_id, line_no),
    KEY idx_poi_product (product_id),

    -- 明细依附于表头（组合关系），所以这里用物理外键：
    -- 一条明细没有表头就是脏数据，数据库层面直接不允许。
    -- 注意 supplier_id / product_id 没有加外键，理由见 0001/0002 注释：
    -- 主数据只停用不删除，且将来可能做归档或分库，保持逻辑关联更灵活。
    CONSTRAINT fk_poi_order FOREIGN KEY (order_id) REFERENCES purchase_orders (id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '采购订单明细';
