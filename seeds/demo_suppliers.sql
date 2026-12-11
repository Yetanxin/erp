-- =============================================================
-- seeds/demo_suppliers.sql —— 演示用供应商数据（可选执行）
-- 采购订单必须先有供应商，所以这些数据是跑通采购闭环的前提。
-- 幂等：靠 code 唯一索引 + ON DUPLICATE KEY UPDATE，可重复执行。
-- =============================================================

INSERT INTO suppliers (code, name, contact, phone, address, status, remark)
VALUES
  ('GYS-001', '华东日用品供应站', '张三', '13800000001', '上海市普陀区某某路 88 号', 1, '月结 30 天'),
  ('GYS-002', '北方办公用品有限公司', '李四', '13800000002', '北京市朝阳区某某街 12 号', 1, ''),
  ('GYS-003', '诚信五金经营部', '王五', '13800000003', '杭州市余杭区某某市场 A-15', 1, '小额现金结算')
ON DUPLICATE KEY UPDATE name = VALUES(name), contact = VALUES(contact), phone = VALUES(phone), address = VALUES(address);
