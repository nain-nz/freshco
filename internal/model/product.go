package model

import "time"

// Status produk.
const (
	StatusAvailable      = "available"       // dibuat admin, belum diklaim
	StatusPendingPayment = "pending_payment" // sudah diklaim, pembayaran belum lunas
	StatusActive         = "active"
	StatusSuspended      = "suspended"
)

// Role di produk: hanya pemilik.
const RoleOwner = "owner"

// Status tagihan.
const (
	PayPending = "pending"
	PayPaid    = "paid"
	PayExpired = "expired"
	PayFailed  = "failed"
)

type Product struct {
	ID        int        `json:"id"`
	Serial    string     `json:"serial"`
	Status    string     `json:"status"`
	ClaimedAt *time.Time `json:"claimed_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// MyProduct = produk milik user yang sedang login (dipakai app untuk menentukan halaman).
type MyProduct struct {
	ID     int    `json:"id"`
	Serial string `json:"serial"`
	Status string `json:"status"`
	Role   string `json:"role"` // selalu owner
}

type Order struct {
	ID        int `json:"id"`
	ProductID int `json:"product_id"`
	UserID    int `json:"user_id"`
	Total     int `json:"total"`
	// SubscriptionFee: langganan per bulan untuk order ini (0 = tanpa langganan).
	SubscriptionFee int       `json:"subscription_fee"`
	CreatedAt       time.Time `json:"created_at"`
}

type Payment struct {
	ID              int        `json:"id"`
	OrderID         int        `json:"order_id"`
	Seq             int        `json:"seq"`    // 0 = pembayaran produk, 1..n = langganan bulanan
	Amount          int        `json:"amount"` // total yang ditagihkan
	Fee             int        `json:"fee"`    // bagian langganan di dalam Amount; 0 untuk pembayaran produk
	DueDate         time.Time  `json:"due_date"`
	Method          *string    `json:"method"`
	ProviderOrderID *string    `json:"provider_order_id,omitempty"`
	QRExpiresAt     *time.Time `json:"qr_expires_at,omitempty"` // QR terakhir; kosong kalau belum pernah dibuat
	Status          string     `json:"status"`
	PaidAt          *time.Time `json:"paid_at"`
}

// AdminProduct = baris di daftar produk admin (dengan pemilik dan ringkasan tagihan).
type AdminProduct struct {
	Product
	OwnerID       *int    `json:"owner_id"`
	OwnerUsername *string `json:"owner_username"`
	OwnerEmail    *string `json:"owner_email"`
	PaidCount     int     `json:"paid_count"`
	PaymentCount  int     `json:"payment_count"`
}

type AdminProductDetail struct {
	AdminProduct
	Order    *Order    `json:"order"`
	Payments []Payment `json:"payments"`
}
