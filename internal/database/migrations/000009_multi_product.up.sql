-- Multi-produk: tiap box punya ID (serial) dan satu pemilik (products.owner_id).
-- Pembayaran: order + tagihan (produk dibayar sekali lunas, lalu langganan bulanan).
-- Sensor suhu jadi 4 titik.

ALTER TABLE users
    ADD COLUMN role ENUM('user', 'admin') NOT NULL DEFAULT 'user' AFTER password;

CREATE TABLE products (
    id         INT AUTO_INCREMENT PRIMARY KEY,
    serial     VARCHAR(20) NOT NULL UNIQUE,   -- ID publik, dipakai di topic MQTT
    claim_hash CHAR(64)    NOT NULL UNIQUE,   -- hash kode klaim (kode asli tidak disimpan)
    status     ENUM('available', 'pending_payment', 'active', 'suspended') NOT NULL DEFAULT 'available',
    owner_id   INT         NULL,              -- pemilik (user yang mengklaim); NULL = belum diklaim
    claimed_at DATETIME    NULL,
    created_at DATETIME    NOT NULL,
    INDEX idx_products_owner (owner_id),
    CONSTRAINT fk_products_owner FOREIGN KEY (owner_id) REFERENCES users(id) ON DELETE SET NULL
);

CREATE TABLE orders (
    id         INT AUTO_INCREMENT PRIMARY KEY,
    product_id INT              NOT NULL UNIQUE,
    user_id    INT              NOT NULL,
    total      INT UNSIGNED     NOT NULL,       -- harga produk, dibayar sekali lunas
    created_at DATETIME         NOT NULL,
    CONSTRAINT fk_orders_product FOREIGN KEY (product_id) REFERENCES products(id),
    CONSTRAINT fk_orders_user    FOREIGN KEY (user_id)    REFERENCES users(id)
);

CREATE TABLE payments (
    id                INT AUTO_INCREMENT PRIMARY KEY,
    order_id          INT              NOT NULL,
    seq               TINYINT UNSIGNED NOT NULL,   -- 0 = pembayaran produk, 1..n = langganan bulanan
    amount            INT UNSIGNED     NOT NULL,
    due_date          DATE             NOT NULL,
    method            ENUM('midtrans', 'cash') NULL,
    provider_order_id VARCHAR(50)      NULL UNIQUE,
    status            ENUM('pending', 'paid', 'expired', 'failed') NOT NULL DEFAULT 'pending',
    paid_at           DATETIME         NULL,
    confirmed_by      INT              NULL,
    created_at        DATETIME         NOT NULL,
    UNIQUE KEY uq_payments_order_seq (order_id, seq),
    CONSTRAINT fk_payments_order FOREIGN KEY (order_id)     REFERENCES orders(id) ON DELETE CASCADE,
    CONSTRAINT fk_payments_admin FOREIGN KEY (confirmed_by) REFERENCES users(id)  ON DELETE SET NULL
);

-- Data lama (satu box) dipindah ke produk 1. Hanya dibuat kalau sudah ada data sensor/alert;
-- instalasi baru tidak mendapat produk ini. Produk ini belum diklaim: admin menekan
-- "reset kode klaim" untuk mendapat kodenya.
INSERT INTO products (serial, claim_hash, status, claimed_at, created_at)
SELECT 'FC-LEGACY', SHA2('legacy-tidak-bisa-ditebak', 256), 'available', NULL, NOW()
FROM DUAL
WHERE EXISTS (SELECT 1 FROM readings) OR EXISTS (SELECT 1 FROM alerts);

-- Tanpa produk lama, pengaturan global bawaan tidak punya pemilik; hapus saja
-- (pengaturan bawaan dibuat per produk saat admin menambah produk).
DELETE FROM settings WHERE NOT EXISTS (SELECT 1 FROM products);

-- settings: kunci jadi (product_id, key)
ALTER TABLE settings
    ADD COLUMN product_id INT NOT NULL DEFAULT 1 FIRST,
    DROP PRIMARY KEY,
    ADD PRIMARY KEY (product_id, `key`),
    ADD CONSTRAINT fk_settings_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE;
ALTER TABLE settings ALTER COLUMN product_id DROP DEFAULT;

-- sensor suhu: tengah -> kiri (posisi berubah), jadi data channel itu dibuang.
-- Alert suhu tinggi lama (terikat channel tengah) tetap disimpan tanpa channel.
UPDATE alerts SET channel_id = NULL WHERE channel_id = 2;
DELETE FROM readings WHERE channel_id = 2;
UPDATE channels SET name = 'suhu_kiri' WHERE id = 2;
-- channel 8 (suhu_kanan) dibuat oleh: go run . seed

-- readings: kunci jadi (product_id, time, channel_id)
ALTER TABLE readings
    ADD COLUMN product_id INT NOT NULL DEFAULT 1 FIRST,
    DROP PRIMARY KEY,
    ADD PRIMARY KEY (product_id, `time`, channel_id),
    ADD INDEX idx_readings_product_channel_time (product_id, channel_id, `time`),
    ADD CONSTRAINT fk_readings_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE;
ALTER TABLE readings ALTER COLUMN product_id DROP DEFAULT;

-- alerts
ALTER TABLE alerts
    ADD COLUMN product_id INT NOT NULL DEFAULT 1 AFTER id,
    ADD INDEX idx_alerts_product_time (product_id, `time`),
    ADD CONSTRAINT fk_alerts_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE;
ALTER TABLE alerts ALTER COLUMN product_id DROP DEFAULT;
