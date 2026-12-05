-- Skema lengkap Smart Food Box (hasil gabungan migration lama 1-14).
--
-- Ringkasan model data:
--  * users          : akun. role 'user' atau 'admin'.
--  * products       : satu box = satu produk (serial dipakai di topic MQTT). Dimiliki satu user
--                     lewat products.owner_id (NULL = belum diklaim).
--  * orders         : satu order per produk. Produk dibayar sekali lunas (tanpa DP / cicilan).
--  * payments       : tagihan. seq 0 = pembayaran produk, seq 1..n = langganan bulanan.
--  * settings, readings, alerts : data per produk.
--  * devices, channels : daftar perangkat dan sensor (diisi oleh: go run . seed).

CREATE TABLE users (
    id                    INT AUTO_INCREMENT PRIMARY KEY,
    username              VARCHAR(50)  NOT NULL UNIQUE,
    email                 VARCHAR(100) NOT NULL UNIQUE,
    phone                 VARCHAR(20)  NULL,
    birth_date            DATE         NULL,
    birth_date_changed_at DATETIME     NULL,           -- kapan tanggal lahir terakhir DIUBAH (maks. seminggu sekali)
    address               VARCHAR(255) NULL,
    password              VARCHAR(255) NOT NULL,
    role                  ENUM('user', 'admin') NOT NULL DEFAULT 'user',
    email_verified_at     DATETIME     NULL,
    token_version         INT          NOT NULL DEFAULT 0,  -- dinaikkan saat password diganti, mencabut token lama
    created_at            TIMESTAMP    NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE otp_codes (
    id         INT AUTO_INCREMENT PRIMARY KEY,
    user_id    INT              NOT NULL,
    purpose    VARCHAR(20)      NOT NULL,
    code_hash  CHAR(64)         NOT NULL,
    attempts   TINYINT UNSIGNED NOT NULL DEFAULT 0,
    expires_at DATETIME         NOT NULL,
    used_at    DATETIME         NULL,
    created_at DATETIME         NOT NULL,
    INDEX idx_otp_user_purpose (user_id, purpose, id),
    CONSTRAINT fk_otp_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE devices (
    id   TINYINT UNSIGNED PRIMARY KEY,
    name VARCHAR(50) NOT NULL
);

CREATE TABLE channels (
    id        TINYINT UNSIGNED PRIMARY KEY,
    device_id TINYINT UNSIGNED NOT NULL,
    name      VARCHAR(30)      NOT NULL UNIQUE,
    CONSTRAINT fk_channels_device FOREIGN KEY (device_id) REFERENCES devices(id)
);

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
    id               INT AUTO_INCREMENT PRIMARY KEY,
    product_id       INT          NOT NULL UNIQUE,
    user_id          INT          NOT NULL,
    total            INT UNSIGNED NOT NULL,           -- harga produk, dibayar sekali lunas
    subscription_fee INT          NOT NULL DEFAULT 0, -- langganan per bulan untuk order ini (0 = tanpa langganan)
    created_at       DATETIME     NOT NULL,
    CONSTRAINT fk_orders_product FOREIGN KEY (product_id) REFERENCES products(id),
    CONSTRAINT fk_orders_user    FOREIGN KEY (user_id)    REFERENCES users(id)
);

CREATE TABLE payments (
    id                INT AUTO_INCREMENT PRIMARY KEY,
    order_id          INT              NOT NULL,
    seq               TINYINT UNSIGNED NOT NULL,   -- 0 = pembayaran produk, 1..n = langganan bulanan
    amount            INT UNSIGNED     NOT NULL,   -- TOTAL yang dibayar (sudah termasuk fee)
    fee               INT              NOT NULL DEFAULT 0,  -- bagian langganan di dalam amount; 0 untuk pembayaran produk
    due_date          DATE             NOT NULL,
    method            ENUM('qris', 'cash') NULL,
    provider_order_id VARCHAR(50)      NULL UNIQUE,
    qr_string         TEXT             NULL,       -- QR yang sudah dibuat disimpan: tagihan sama = QR sama
    qr_url            VARCHAR(255)     NULL,       -- gambar QR dari penyedia (dipakai di sandbox)
    qr_expires_at     DATETIME         NULL,
    status            ENUM('pending', 'paid', 'expired', 'failed') NOT NULL DEFAULT 'pending',
    paid_at           DATETIME         NULL,
    confirmed_by      INT              NULL,
    created_at        DATETIME         NOT NULL,
    UNIQUE KEY uq_payments_order_seq (order_id, seq),
    CONSTRAINT fk_payments_order FOREIGN KEY (order_id)     REFERENCES orders(id) ON DELETE CASCADE,
    CONSTRAINT fk_payments_admin FOREIGN KEY (confirmed_by) REFERENCES users(id)  ON DELETE SET NULL
);

CREATE TABLE settings (
    product_id INT          NOT NULL,
    `key`      VARCHAR(50)  NOT NULL,
    `value`    VARCHAR(100) NOT NULL,
    updated_at TIMESTAMP    NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (product_id, `key`),
    CONSTRAINT fk_settings_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
);

CREATE TABLE readings (
    product_id INT              NOT NULL,
    `time`     DATETIME(3)      NOT NULL,
    channel_id TINYINT UNSIGNED NOT NULL,
    `value`    FLOAT            NOT NULL,
    PRIMARY KEY (product_id, `time`, channel_id),
    INDEX idx_readings_channel_time (channel_id, `time`),
    INDEX idx_readings_product_channel_time (product_id, channel_id, `time`),
    CONSTRAINT fk_readings_channel FOREIGN KEY (channel_id) REFERENCES channels(id),
    CONSTRAINT fk_readings_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
);

CREATE TABLE alerts (
    id           INT AUTO_INCREMENT PRIMARY KEY,
    product_id   INT              NOT NULL,
    `time`       DATETIME         NOT NULL,
    channel_id   TINYINT UNSIGNED NULL,
    type         VARCHAR(30)      NOT NULL,
    `value`      FLOAT            NULL,
    acknowledged BOOLEAN          NOT NULL DEFAULT FALSE,
    INDEX idx_alerts_time (`time`),
    INDEX idx_alerts_product_time (product_id, `time`),
    CONSTRAINT fk_alerts_channel FOREIGN KEY (channel_id) REFERENCES channels(id),
    CONSTRAINT fk_alerts_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
);
