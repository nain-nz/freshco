-- Target suhu dan kecepatan fan tidak dipakai lagi. Alert suhu kini memakai satu
-- batas suhu (temp_threshold_c), dan ambang gas berupa nilai ADC (bukan ppm).
DELETE FROM settings WHERE `key` IN ('target_temp', 'fan_speed', 'temp_tolerance_c');

INSERT INTO settings (product_id, `key`, `value`)
SELECT id, 'temp_threshold_c', '30' FROM products
ON DUPLICATE KEY UPDATE `value` = `value`;

-- Satuan gas berubah dari ppm ke ADC: nilai lama (mis. 400 ppm) tidak berlaku.
UPDATE settings SET `value` = '2600' WHERE `key` = 'gas_threshold';
