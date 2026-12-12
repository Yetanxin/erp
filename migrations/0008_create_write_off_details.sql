-- =============================================================
-- 0008_create_write_off_details.sql —— 核销分配明细
--
-- 这张表是「付款 ↔ 应付」多对多关系的连接表：
--   一行 = "某笔付款拿出多少钱，冲抵某张应付单"。
--
-- 为什么必须单独一张表：
--   一笔付款可能结清多张应付；一张应付也可能被多笔付款分摊。
--   把金额塞进 payments 或 accounts_payable 的单个字段，
--   既表达不了多对多，也丢失"哪笔钱结了哪张单"的追溯能力。
-- =============================================================

CREATE TABLE IF NOT EXISTS write_off_details (
    id         BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',

    payment_id BIGINT UNSIGNED  NOT NULL COMMENT '付款单 ID',
    payable_id BIGINT UNSIGNED  NOT NULL COMMENT '应付单 ID',

    -- 本次分配的金额。所有分配的合计不能超过付款的未核销余额，
    -- 单笔也不能超过应付的未结金额（校验在事务内用 SQL 完成，见 repo）。
    amount     DECIMAL(14,2)    NOT NULL COMMENT '本次核销金额',

    created_by VARCHAR(64)      NOT NULL DEFAULT 'system' COMMENT '操作人',
    created_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',

    PRIMARY KEY (id),

    -- 这里**不加唯一键**（原设计是 (payment_id, payable_id) 唯一，后来改掉了）：
    -- 同一笔付款可能需要分多次核销同一张应付（先核 5.00，过几天再核 6.88），
    -- 每次操作留一条明细，才好审计与逐条撤销。
    -- 防重复提交不靠这里：额度校验（合计不超付款余额、单笔不超应付未结）
    -- 在事务内完成，重复提交会被额度校验挡住。
    KEY idx_wo_payment_payable (payment_id, payable_id),
    KEY idx_wo_payable (payable_id),

    CONSTRAINT fk_wo_payment FOREIGN KEY (payment_id) REFERENCES payments (id),
    CONSTRAINT fk_wo_payable FOREIGN KEY (payable_id) REFERENCES accounts_payable (id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '核销分配明细';
