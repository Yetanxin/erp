-- =============================================================
-- 0005_create_accounts_payable.sql —— 应付账款
--
-- 生成时点：采购入库确认时，与入库单在**同一个事务**里生成。
-- 原因：入库与应付是同一件事的两个方面——
--   货收了，就欠供应商钱。如果分两个事务，中途失败就会出现
--   "库存加了但没有应付"，月底对账时这笔钱就凭空消失了。
--
-- 本轮只做"生成 + 列表查询"；付款与核销在下一轮实现，
-- 但 settled_amount / status 两列现在就留好，届时只更新它们，不必 ALTER TABLE。
-- =============================================================

CREATE TABLE IF NOT EXISTS accounts_payable (
    id             BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',

    -- 应付单号：AP20261211-0001（与采购单 PO、入库单 PR 共用 doc_no_seq 计数器）。
    payable_no     VARCHAR(32)      NOT NULL COMMENT '应付单号，如 AP20261211-0001',

    supplier_id    BIGINT UNSIGNED  NOT NULL COMMENT '供应商 ID',

    -- 记录来源入库单和来源采购订单：
    --   追溯时能从应付一路点到入库单、再点到采购订单；
    --   同时 receipt_id 上的唯一索引保证"一张入库单只生成一张应付"。
    receipt_id     BIGINT UNSIGNED  NOT NULL COMMENT '来源入库单 ID',
    order_id       BIGINT UNSIGNED  NOT NULL COMMENT '来源采购订单 ID',

    -- 应付金额直接取入库单金额，不在财务侧重新计算：
    -- 这样"应付 = 入库金额"永远成立，对账时不需要再解释差异。
    amount         DECIMAL(14,2)    NOT NULL COMMENT '应付总金额',

    -- 已核销金额：付款登记并核销后累加。未结金额 = amount - settled_amount。
    -- 之所以不单独存"未结金额"，是为了避免两个字段不同步；
    -- 未结金额永远由数据库算出来（见页面查询）。
    settled_amount DECIMAL(14,2)    NOT NULL DEFAULT 0.00 COMMENT '已核销金额',

    -- 0=未结清 1=部分结清 2=已结清
    status         TINYINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '0=未结清 1=部分结清 2=已结清',

    -- 账期/到期日：V1.0 暂不启用（允许为空），字段先留，等做账龄分析时再填。
    due_date       DATE             NULL COMMENT '到期日（V1.0 暂不使用）',

    remark         VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '备注',
    created_at     DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at     DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',

    PRIMARY KEY (id),
    UNIQUE KEY uk_ap_payable_no (payable_no),

    -- 一张入库单只能生成一张应付：防止入库重试或并发导致重复挂账。
    UNIQUE KEY uk_ap_receipt (receipt_id),

    KEY idx_ap_supplier_status (supplier_id, status),
    KEY idx_ap_status_id (status, id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '应付账款';
