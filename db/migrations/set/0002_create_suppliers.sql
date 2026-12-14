-- =============================================================
-- 0002_create_suppliers.sql —— 供应商基础资料
--
-- 采购订单必须有供应商，所以它是采购闭环的前置数据。
-- 结构刻意与 products 保持一致的风格（主键、状态、时间戳、命名前缀），
-- 目的是让后续模块"看得懂一处就看得懂全部"，降低维护成本。
-- =============================================================

CREATE TABLE IF NOT EXISTS suppliers (
    id         BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT COMMENT '主键',

    -- 供应商编码由人工维护（如 GYS-001），业务唯一，同样靠唯一索引兜底。
    code       VARCHAR(32)      NOT NULL COMMENT '供应商编码，业务唯一',

    name       VARCHAR(128)     NOT NULL COMMENT '供应商名称',

    contact    VARCHAR(64)      NOT NULL DEFAULT '' COMMENT '联系人',
    phone      VARCHAR(32)      NOT NULL DEFAULT '' COMMENT '联系电话',

    -- 地址用单行文本即可；V1.0 不做省市区结构化拆分（那属于主数据治理，不是核心闭环）。
    address    VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '地址',

    -- 停用而非删除：供应商一旦被采购单引用，删除会破坏单据追溯。
    status     TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',

    remark     VARCHAR(255)     NOT NULL DEFAULT '' COMMENT '备注',

    created_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at DATETIME         NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '最后修改时间',

    PRIMARY KEY (id),
    UNIQUE KEY uk_suppliers_code (code),
    KEY idx_suppliers_status_id (status, id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_general_ci
  COMMENT = '供应商基础资料';
