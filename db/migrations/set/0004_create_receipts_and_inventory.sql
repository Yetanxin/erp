-- =============================================================
-- 0004_create_receipts_and_inventory.sql
--   仓库、库存余额、库存流水、采购入库单（主表 + 明细）
--
-- 这一步是整个系统第一次"库存真的发生变化"，
-- 也是"事务边界"第一次跨越 4 张表：入库单 + 库存余额 + 库存流水 + 订单状态。
-- =============================================================

-- -------------------------------------------------------------
-- 仓库
--
-- V1.0 只有一个默认仓库，但表仍然要建：
-- 库存的每条记录都必须回答"货在哪儿"，这是数据结构问题，不是功能问题。
-- 先建表、先给 id=1 的默认仓，接口里固定用 1，将来加仓库时不必改表结构。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS warehouses (
    id         BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    code       VARCHAR(32)      NOT NULL COMMENT '仓库编码',
    name       VARCHAR(64)      NOT NULL COMMENT '仓库名称',
    status     TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',
    created_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',
    PRIMARY KEY (id),
    UNIQUE KEY uk_warehouses_code (code)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '仓库';

-- 默认仓库（系统数据，随结构一起就位；可重复执行）
INSERT INTO warehouses (id, code, name, status)
VALUES (1, 'WH-01', '默认仓库', 1)
ON DUPLICATE KEY UPDATE name = VALUES(name);

-- -------------------------------------------------------------
-- 库存余额（当前结果）
--
-- 它回答"某个仓库里某个商品现在有多少"，是列表页/低库存提示的数据源。
-- 余额本身是流水累加的结果，两者必须在同一事务中维护，否则会出现
-- "流水记录入库了 10 个，余额却还是 0"这种账实不符。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS inventory_balances (
    id           BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    warehouse_id BIGINT UNSIGNED  NOT NULL COMMENT '仓库 ID',
    product_id   BIGINT UNSIGNED  NOT NULL COMMENT '商品 ID',

    -- 余额允许为负吗？业务上不允许（手册明确"不允许负库存"）。
    -- 但这里不加 CHECK：MySQL 5.7 会解析 CHECK 却不执行，
    -- 真正的防线是出库时的条件更新（下一轮实现）。
    quantity     DECIMAL(14,3)    NOT NULL DEFAULT 0.000 COMMENT '当前库存数量',

    created_at   DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at   DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',

    PRIMARY KEY (id),
    -- 同一仓库同一商品只能有一行余额；靠这个唯一键做"有则加、无则插"的原子 upsert。
    UNIQUE KEY uk_inv_balance_wh_product (warehouse_id, product_id),
    KEY idx_inv_balance_product (product_id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '库存余额';

-- -------------------------------------------------------------
-- 库存流水（变化历史）
--
-- 每一条库存变化都必须留下痕迹，并记录"来源是哪张单"，
-- 否则对账时无法回答"这 10 个是哪儿来的"。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS inventory_movements (
    id             BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    warehouse_id   BIGINT UNSIGNED  NOT NULL COMMENT '仓库 ID',
    product_id     BIGINT UNSIGNED  NOT NULL COMMENT '商品 ID',

    -- 业务类型：PURCHASE_IN 采购入库、SALE_OUT 销售出库、SALE_RETURN 销售退货……
    -- 用字符串而不是数字：日志/排查时人能直接看懂，且新增类型不需要改表。
    biz_type       VARCHAR(16)      NOT NULL COMMENT '业务类型，如 PURCHASE_IN',
    biz_id         BIGINT UNSIGNED  NOT NULL COMMENT '来源单据 ID',
    biz_no         VARCHAR(32)      NOT NULL COMMENT '来源单号（快照）',

    -- 变动数量带符号：入库为正、出库为负。
    -- 这样"对某商品的所有流水求和"就等于当前余额，可作为账实核对的校验手段。
    quantity_delta DECIMAL(14,3)    NOT NULL COMMENT '变动数量（入库为正、出库为负）',
    balance_after  DECIMAL(14,3)    NOT NULL COMMENT '本次变动后的余额快照',

    remark         VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '备注',
    created_at     DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',

    PRIMARY KEY (id),

    -- 防重复过账的第二道防线：同一来源单据、同一商品只允许一条流水。
    -- 即使应用层因为重复点击/重试再次调用入库，数据库也会直接拒绝（Error 1062）。
    UNIQUE KEY uk_inv_move_source (biz_type, biz_id, product_id),
    KEY idx_inv_move_product (product_id, id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '库存流水';

-- -------------------------------------------------------------
-- 采购入库单（主表）
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS purchase_receipts (
    id           BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    receipt_no   VARCHAR(32)      NOT NULL COMMENT '入库单号，如 PR20261211-0001',
    order_id     BIGINT UNSIGNED  NOT NULL COMMENT '来源采购订单 ID',
    supplier_id  BIGINT UNSIGNED  NOT NULL COMMENT '供应商 ID（冗余，便于单据独立查询）',
    warehouse_id BIGINT UNSIGNED  NOT NULL COMMENT '入库仓库 ID',

    -- 0=草稿 1=已确认 2=已取消。当前流程一次性确认，所以写入即 1。
    status       TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '0=草稿 1=已确认 2=已取消',
    total_amount DECIMAL(14,2)    NOT NULL DEFAULT 0.00 COMMENT '入库金额（由订单金额带入）',

    remark       VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '备注',
    created_by   VARCHAR(64)      NOT NULL DEFAULT 'system' COMMENT '创建人',
    created_at   DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at   DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',

    PRIMARY KEY (id),
    UNIQUE KEY uk_pr_receipt_no (receipt_no),

    -- 一张采购订单只能入库一次（V1.0 不做分批收货）。
    -- 这条唯一约束是"重复入库"最可靠的防线：并发下两次请求也只有一个能成功。
    UNIQUE KEY uk_pr_order (order_id),
    KEY idx_pr_status_id (status, id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '采购入库单主表';

-- -------------------------------------------------------------
-- 采购入库单明细
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS purchase_receipt_items (
    id           BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',
    receipt_id   BIGINT UNSIGNED  NOT NULL COMMENT '入库单 ID',
    line_no      INT UNSIGNED     NOT NULL COMMENT '行号',
    product_id   BIGINT UNSIGNED  NOT NULL COMMENT '商品 ID',

    -- 同样是快照：入库单打印出来必须与实物签收单一致，不随商品主数据变化。
    product_sku  VARCHAR(32)      NOT NULL COMMENT '商品编码（快照）',
    product_name VARCHAR(128)     NOT NULL COMMENT '商品名称（快照）',
    unit         VARCHAR(16)      NOT NULL COMMENT '单位（快照）',

    quantity     DECIMAL(14,3)    NOT NULL COMMENT '入库数量',
    unit_price   DECIMAL(12,4)    NOT NULL COMMENT '入库单价',
    amount       DECIMAL(14,2)    NOT NULL COMMENT '行金额',

    PRIMARY KEY (id),
    UNIQUE KEY uk_pri_receipt_line (receipt_id, line_no),
    KEY idx_pri_product (product_id),
    CONSTRAINT fk_pri_receipt FOREIGN KEY (receipt_id) REFERENCES purchase_receipts (id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '采购入库单明细';
