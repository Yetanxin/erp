-- =============================================================
-- 0007_create_payments.sql —— 付款单
--
-- 付款与应付是"两张表"而不是"一个字段"：
--   一笔付款可能核销多张应付单，一张应付单也可能被多笔付款核销。
--   这种多对多关系必须用"分配明细"（下一轮的 write_off_details）来表达，
--   不能塞进 accounts_payable 的一个字段里。
--
-- 本轮只做"登记付款"（钱付出去这件事本身）；
-- 核销（把付款分配到具体应付单）在下一轮实现，届时会更新两边的 settled_amount。
-- =============================================================

CREATE TABLE IF NOT EXISTS payments (
    id             BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',

    payment_no     VARCHAR(32)      NOT NULL COMMENT '付款单号，如 PY20261212-0001',

    supplier_id    BIGINT UNSIGNED  NOT NULL COMMENT '收款供应商',

    -- 付款总额（本次实际付出多少钱）。
    amount         DECIMAL(14,2)    NOT NULL COMMENT '付款金额',

    -- 已核销金额：这一笔钱已经分配到应付单上的部分。
    -- 未核销余额 = amount - settled_amount。
    -- 刚登记时是 0：钱付了但还没指定"用于结哪几张账"。
    settled_amount DECIMAL(14,2)    NOT NULL DEFAULT 0.00 COMMENT '已核销金额',

    -- 业务日期（钱实际付出/银行回单上的日期），与记录创建时间不是一回事。
    paid_at        DATE             NOT NULL COMMENT '付款日期',

    method         VARCHAR(16)      NOT NULL DEFAULT '转账' COMMENT '付款方式：转账/现金/支票',

    -- 1=有效 2=已撤销。本轮不会产生"已撤销"，但撤销/反核销需要它，
    -- 先把字段留好，避免下一轮 ALTER TABLE。
    status         TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=有效 2=已撤销',

    remark         VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '备注',

    created_by     VARCHAR(64)      NOT NULL DEFAULT 'system' COMMENT '创建人',
    created_at     DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at     DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',

    PRIMARY KEY (id),
    UNIQUE KEY uk_payments_no (payment_no),
    KEY idx_payments_supplier (supplier_id, id),
    KEY idx_payments_status (status, id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '付款单';
