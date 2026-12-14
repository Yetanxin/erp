-- =============================================================
-- seeds/reset_business_data.sql
-- 把系统还原成「从 0 开始」的状态，用于演示与验收前重置。
--
-- 清空：所有业务单据、库存余额/流水、应付/付款/核销、会话、单号计数
-- 保留：商品、供应商、仓库、用户（主数据不清，否则连单都开不出来）
--
-- 用法：
--   mysql --default-character-set=utf8mb4 -u erp_a -p erp < seeds/reset_business_data.sql
--
-- 注意：这是**破坏性操作**，只在开发/演示环境使用，生产环境不要执行。
-- =============================================================

SET FOREIGN_KEY_CHECKS = 0;

-- 财务（先删引用方，再删主表）
TRUNCATE TABLE write_off_details;
TRUNCATE TABLE payments;
TRUNCATE TABLE accounts_payable;

-- 库存
TRUNCATE TABLE inventory_movements;
TRUNCATE TABLE inventory_balances;

-- 采购（明细先于主表）
TRUNCATE TABLE purchase_receipt_items;
TRUNCATE TABLE purchase_receipts;
TRUNCATE TABLE purchase_order_items;
TRUNCATE TABLE purchase_orders;

-- 系统数据
TRUNCATE TABLE doc_no_seq;   -- 单号从 0001 重新开始
TRUNCATE TABLE sessions;     -- 所有人需要重新登录（演示前重置会话很合适）

SET FOREIGN_KEY_CHECKS = 1;

-- 自检：以下应全为 0
SELECT
  (SELECT COUNT(*) FROM purchase_orders)     AS purchase_orders,
  (SELECT COUNT(*) FROM purchase_receipts)   AS receipts,
  (SELECT COUNT(*) FROM inventory_balances)  AS balances,
  (SELECT COUNT(*) FROM accounts_payable)    AS payables,
  (SELECT COUNT(*) FROM payments)            AS payments,
  (SELECT COUNT(*) FROM write_off_details)   AS write_offs,
  (SELECT COUNT(*) FROM products)            AS products_kept,
  (SELECT COUNT(*) FROM suppliers)           AS suppliers_kept,
  (SELECT COUNT(*) FROM users)               AS users_kept;
