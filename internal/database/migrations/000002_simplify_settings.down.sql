DELETE FROM settings WHERE `key` = 'temp_threshold_c';

INSERT INTO settings (product_id, `key`, `value`)
SELECT id, 'target_temp', '8' FROM products
ON DUPLICATE KEY UPDATE `value` = `value`;
INSERT INTO settings (product_id, `key`, `value`)
SELECT id, 'fan_speed', '70' FROM products
ON DUPLICATE KEY UPDATE `value` = `value`;
INSERT INTO settings (product_id, `key`, `value`)
SELECT id, 'temp_tolerance_c', '3' FROM products
ON DUPLICATE KEY UPDATE `value` = `value`;

UPDATE settings SET `value` = '400' WHERE `key` = 'gas_threshold';
