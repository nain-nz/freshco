//go:build integration

package main

// Tes alur lengkap lewat HTTP: admin membuat produk, klaim, tagihan tunggal Rp500.000 (tanpa
// DP/cicilan), konfirmasi cash, pemisahan data antar produk, langganan telat -> suspend,
// webhook Midtrans.
// Butuh database kosong yang sudah di-migrate + seed (DB_* dari environment):
//   go test -tags integration -run TestFlow -v .

import (
	"bytes"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"freshco/internal/config"
	"freshco/internal/database"
	"freshco/internal/mailer"
	"freshco/internal/model"
	"freshco/internal/payment"
	"freshco/internal/service"
)

type fakePub struct{ serials []string }

func (f *fakePub) PublishSettings(serial string, _ model.Settings) error {
	f.serials = append(f.serials, serial)
	return nil
}

type env struct {
	t    *testing.T
	h    http.Handler
	db   *sql.DB
	auth *service.AuthService
	pay  *service.PaymentService
	cfg  config.Config
}

func (e *env) call(method, path, token string, body any) (int, map[string]any) {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, req)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (e *env) want(status int, got int, body map[string]any, what string) {
	e.t.Helper()
	if got != status {
		e.t.Fatalf("%s: status %d, mau %d, body=%v", what, got, status, body)
	}
}

func (e *env) newUser(name string) string {
	hash, _ := bcrypt.GenerateFromPassword([]byte("Passw0rd!"), bcrypt.MinCost)
	_, err := e.db.Exec("INSERT INTO users (username, email, password, email_verified_at) VALUES (?, ?, ?, NOW())",
		name, name+"@example.com", string(hash))
	if err != nil {
		e.t.Fatal(err)
	}
	_, tok, err := e.auth.Login(name+"@example.com", "Passw0rd!")
	if err != nil {
		e.t.Fatal(err)
	}
	return tok
}

func f(v any, k string) any { return v.(map[string]any)[k] }

func TestFlow(t *testing.T) {
	cfg := config.Load()
	cfg.MidtransServerKey = "test-server-key"
	cfg.ProductPrice = 500000
	cfg.SubscriptionFee = 15000
	cfg.OverdueDays = 7
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mail, _ := mailer.New(cfg)
	secret := []byte(cfg.JWTSecret)
	otp := service.NewOTPService(db, mail, secret, "Test")
	auth := service.NewAuthService(db, otp, secret)
	products := service.NewProductService(db, cfg)
	pay := service.NewPaymentService(db, cfg, payment.NewMidtrans(cfg.MidtransServerKey, true))
	pub := &fakePub{}
	h := newRouter(deps{
		Auth: auth, Product: products, Payment: pay,
		Reading: service.NewReadingService(db), Alert: service.NewAlertService(db),
		Setting: service.NewSettingService(db, pub),
	})
	e := &env{t: t, h: h, db: db, auth: auth, pay: pay, cfg: cfg}

	suffix := fmt.Sprint(time.Now().UnixNano() % 1000000)
	admin := e.newUser("adm" + suffix)
	if _, err := db.Exec("UPDATE users SET role='admin' WHERE username=?", "adm"+suffix); err != nil {
		t.Fatal(err)
	}
	_, admin, _ = auth.Login("adm"+suffix+"@example.com", "Passw0rd!") // token baru setelah role berubah
	a, b, c, d := e.newUser("a"+suffix), e.newUser("b"+suffix), e.newUser("c"+suffix), e.newUser("d"+suffix)

	// ---- admin membuat produk ----
	st, body := e.call("POST", "/api/admin/products", a, nil)
	e.want(403, st, body, "user biasa tidak boleh membuat produk")
	st, body = e.call("POST", "/api/admin/products", admin, nil)
	e.want(201, st, body, "admin membuat produk")
	claim := body["claim_code"].(string)
	pid := int(f(body["product"], "id").(float64))
	serial := f(body["product"], "serial").(string)
	if len(claim) != 14 || claim[4] != '-' || !strings.HasPrefix(serial, "FC-") {
		t.Fatalf("format kode salah: %q %q", claim, serial)
	}
	var nSet int
	db.QueryRow("SELECT COUNT(*) FROM settings WHERE product_id=?", pid).Scan(&nSet)
	if nSet != 11 {
		t.Fatalf("pengaturan bawaan %d baris, mau 11", nSet)
	}
	t.Logf("produk %d serial=%s", pid, serial)

	// ---- klaim ----
	st, body = e.call("GET", "/api/me", a, nil)
	e.want(200, st, body, "me")
	if body["product"] != nil {
		t.Fatal("user baru seharusnya belum punya produk")
	}
	st, body = e.call("POST", "/api/products/claim", a, map[string]string{"code": "AAAA-BBBB-CCCC"})
	e.want(400, st, body, "kode klaim salah")
	if body["code"] != "code_invalid" {
		t.Fatalf("code=%v", body["code"])
	}
	st, body = e.call("POST", "/api/products/claim", a, map[string]string{"code": strings.ToLower(strings.ReplaceAll(claim, "-", " "))})
	e.want(200, st, body, "klaim (huruf kecil, spasi) harus tetap benar")
	if f(body["product"], "role") != "owner" || f(body["product"], "status") != "pending_payment" {
		t.Fatalf("hasil klaim: %v", body)
	}
	st, body = e.call("POST", "/api/products/claim", c, map[string]string{"code": claim})
	e.want(400, st, body, "kode klaim hanya sekali pakai")

	P := fmt.Sprintf("/api/products/%d", pid)

	// ---- terkunci sebelum pembayaran lunas ----
	st, body = e.call("GET", P+"/latest", a, nil)
	e.want(403, st, body, "data terkunci sebelum lunas")
	if body["code"] != "product_locked" {
		t.Fatalf("code=%v", body["code"])
	}
	st, body = e.call("GET", P+"/settings", a, nil)
	e.want(403, st, body, "settings terkunci")

	// ---- tagihan: dibuat otomatis, satu pembayaran penuh ----
	st, body = e.call("GET", P+"/billing", a, nil)
	e.want(200, st, body, "billing")
	if body["order"] == nil || int(body["price"].(float64)) != 500000 {
		t.Fatalf("billing awal: %v", body)
	}
	if _, ada := body["dp"]; ada {
		t.Fatalf("billing tidak boleh lagi memuat dp: %v", body)
	}
	pays := body["payments"].([]any)
	if len(pays) != 1 || int(f(pays[0], "amount").(float64)) != 500000 || int(f(pays[0], "seq").(float64)) != 0 {
		t.Fatalf("harus satu tagihan Rp500.000: %v", pays)
	}
	payFirst := int(f(pays[0], "id").(float64))
	st, body = e.call("GET", P+"/billing", a, nil)
	e.want(200, st, body, "billing dibuka lagi")
	if len(body["payments"].([]any)) != 1 {
		t.Fatalf("buka billing berulang tidak boleh menambah tagihan: %v", body["payments"])
	}
	st, body = e.call("POST", P+"/order", a, map[string]int{"tenor": 2})
	e.want(404, st, body, "pilihan cicilan sudah dihapus")

	// bukan pemilik produk: tidak punya akses sama sekali
	st, body = e.call("GET", P+"/billing", b, nil)
	e.want(403, st, body, "non-pemilik tidak boleh melihat tagihan")
	st, body = e.call("GET", P+"/latest", b, nil)
	e.want(403, st, body, "non-pemilik tidak boleh membaca data")
	st, body = e.call("POST", "/api/products/join", b, map[string]string{"code": "ZZZZ-ZZZZ"})
	e.want(404, st, body, "fitur gabung kelompok sudah dihapus")
	st, body = e.call("GET", P+"/members", a, nil)
	e.want(404, st, body, "daftar anggota sudah dihapus")

	// ---- cash: admin konfirmasi, produk aktif ----
	st, body = e.call("POST", fmt.Sprintf("/api/admin/payments/%d/confirm-cash", payFirst), a, nil)
	e.want(403, st, body, "owner tidak boleh konfirmasi cash")
	st, body = e.call("POST", fmt.Sprintf("/api/admin/payments/%d/confirm-cash", payFirst), admin, nil)
	e.want(200, st, body, "admin konfirmasi pembayaran")
	st, body = e.call("POST", fmt.Sprintf("/api/admin/payments/%d/confirm-cash", payFirst), admin, nil)
	e.want(200, st, body, "konfirmasi ulang idempoten")
	st, body = e.call("GET", P+"/latest", a, nil)
	e.want(200, st, body, "data terbuka setelah lunas")
	st, body = e.call("GET", "/api/me", a, nil)
	if f(body["product"], "status") != "active" {
		t.Fatalf("me setelah lunas: %v", body["product"])
	}
	var method string
	var confirmedBy sql.NullInt64
	db.QueryRow("SELECT method, confirmed_by FROM payments WHERE id=?", payFirst).Scan(&method, &confirmedBy)
	if method != "cash" || !confirmedBy.Valid {
		t.Fatalf("method=%q confirmed_by=%v", method, confirmedBy)
	}
	st, body = e.call("PUT", P+"/settings", a, map[string]any{"target_temp": 6})
	e.want(200, st, body, "owner boleh mengubah pengaturan")
	if len(pub.serials) == 0 || pub.serials[len(pub.serials)-1] != serial {
		t.Fatalf("pengaturan harus dikirim ke serial %s, dapat %v", serial, pub.serials)
	}

	// ---- satu user satu produk ----
	st, body = e.call("POST", "/api/admin/products", admin, nil)
	e.want(201, st, body, "produk ke-2")
	claim2 := body["claim_code"].(string)
	pid2 := int(f(body["product"], "id").(float64))
	st, body = e.call("POST", "/api/products/claim", a, map[string]string{"code": claim2})
	e.want(409, st, body, "a sudah punya produk")
	st, body = e.call("POST", "/api/products/claim", d, map[string]string{"code": claim2})
	e.want(200, st, body, "d klaim produk 2")

	// ---- pemisahan data antar produk ----
	var chAtas int
	db.QueryRow("SELECT id FROM channels WHERE name='suhu_atas'").Scan(&chAtas)
	db.Exec("INSERT INTO readings (product_id, `time`, channel_id, `value`) VALUES (?, NOW(3), ?, 11.5), (?, NOW(3), ?, 22.5)", pid, chAtas, pid2, chAtas)
	st, body = e.call("GET", P+"/latest", a, nil)
	e.want(200, st, body, "latest a")
	vals := body["data"].([]any)
	if len(vals) != 1 || f(vals[0], "value").(float64) != 11.5 {
		t.Fatalf("a hanya boleh melihat data produknya: %v", vals)
	}
	st, body = e.call("GET", fmt.Sprintf("/api/products/%d/latest", pid2), a, nil)
	e.want(403, st, body, "a tidak boleh membaca produk lain")
	st, body = e.call("GET", fmt.Sprintf("/api/products/%d/latest", pid), d, nil)
	e.want(403, st, body, "d tidak boleh membaca produk a")
	db.Exec("INSERT INTO alerts (product_id, `time`, channel_id, type, `value`) VALUES (?, NOW(), NULL, 'suhu_tinggi', 15)", pid2)
	st, body = e.call("GET", P+"/alerts", a, nil)
	e.want(200, st, body, "alerts a")
	if len(body["data"].([]any)) != 0 {
		t.Fatalf("alert produk lain bocor: %v", body)
	}

	// ---- admin: daftar & detail ----
	st, body = e.call("GET", "/api/admin/products?q=a"+suffix, admin, nil)
	e.want(200, st, body, "admin cari")
	if l := body["data"].([]any); len(l) != 1 {
		t.Fatalf("pencarian admin: %v", body)
	}
	st, body = e.call("GET", fmt.Sprintf("/api/admin/products/%d", pid), admin, nil)
	e.want(200, st, body, "admin detail")
	if len(body["payments"].([]any)) != 1 || body["owner_username"] != "a"+suffix {
		t.Fatalf("detail: %v", body)
	}
	st, body = e.call("POST", fmt.Sprintf("/api/admin/products/%d/reset-claim", pid), admin, nil)
	e.want(400, st, body, "reset kode klaim hanya produk belum diklaim")

	// ---- langganan telat -> suspend -> lunas -> aktif lagi ----
	// pembayaran produk dibuat 40 hari lalu: tagihan langganan bulan pertama sudah lewat 10 hari
	// (> OverdueDays) dan tagihan bulan kedua belum jatuh tempo.
	db.Exec("UPDATE payments SET due_date = DATE_SUB(CURDATE(), INTERVAL 40 DAY) WHERE id = ?", payFirst)
	n, err := e.pay.SuspendOverdue()
	if err != nil || n != 1 {
		t.Fatalf("SuspendOverdue n=%d err=%v", n, err)
	}
	var subIDs []int
	rows, err := db.Query("SELECT id FROM payments WHERE order_id = (SELECT id FROM orders WHERE product_id = ?) AND seq > 0 ORDER BY seq", pid)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int
		rows.Scan(&id)
		subIDs = append(subIDs, id)
	}
	rows.Close()
	if len(subIDs) != 2 {
		t.Fatalf("tagihan langganan: %v, mau 2", subIDs)
	}
	st, body = e.call("GET", P+"/latest", a, nil)
	e.want(403, st, body, "suspended: data terkunci")
	st, body = e.call("GET", P+"/billing", a, nil)
	e.want(200, st, body, "suspended: tagihan tetap bisa dibuka owner")
	e.call("POST", fmt.Sprintf("/api/admin/payments/%d/confirm-cash", subIDs[0]), admin, nil)
	st, body = e.call("GET", P+"/latest", a, nil)
	e.want(200, st, body, "langganan telat lunas -> aktif lagi")

	// ---- webhook Midtrans ----
	db.Exec("INSERT INTO orders (product_id, user_id, total, subscription_fee, created_at) VALUES (?, (SELECT id FROM users WHERE username=?), 500000, 0, NOW())", pid2, "d"+suffix)
	var oid2 int
	db.QueryRow("SELECT id FROM orders WHERE product_id=?", pid2).Scan(&oid2)
	res, _ := db.Exec("INSERT INTO payments (order_id, seq, amount, due_date, method, provider_order_id, status, created_at) VALUES (?, 0, 500000, CURDATE(), 'qris', ?, 'pending', NOW())", oid2, "SFBTEST-"+suffix)
	payID, _ := res.LastInsertId()
	sig := func(order, code, gross string) string {
		s := sha512.Sum512([]byte(order + code + gross + cfg.MidtransServerKey))
		return hex.EncodeToString(s[:])
	}
	notif := map[string]string{"order_id": "SFBTEST-" + suffix, "status_code": "200", "gross_amount": "500000.00",
		"transaction_status": "settlement", "fraud_status": "accept", "signature_key": "salah"}
	st, body = e.call("POST", "/api/payments/notify", "", notif)
	e.want(403, st, body, "webhook tanda tangan salah")
	notif["signature_key"] = sig("SFBTEST-"+suffix, "200", "500000.00")
	st, body = e.call("POST", "/api/payments/notify", "", notif)
	e.want(200, st, body, "webhook valid")
	st, body = e.call("POST", "/api/payments/notify", "", notif)
	e.want(200, st, body, "webhook berulang (idempoten)")
	var pst string
	db.QueryRow("SELECT status FROM payments WHERE id=?", payID).Scan(&pst)
	var prodSt string
	db.QueryRow("SELECT status FROM products WHERE id=?", pid2).Scan(&prodSt)
	if pst != "paid" || prodSt != "active" {
		t.Fatalf("setelah webhook: payment=%s product=%s", pst, prodSt)
	}
	// notifikasi order_id tak dikenal diabaikan (200)
	n2 := map[string]string{"order_id": "X-1", "status_code": "200", "gross_amount": "1.00", "transaction_status": "settlement"}
	n2["signature_key"] = sig("X-1", "200", "1.00")
	st, body = e.call("POST", "/api/payments/notify", "", n2)
	e.want(200, st, body, "order_id tak dikenal")

	// ---- batas percobaan kode klaim ----
	var got429 bool
	for i := 0; i < 12; i++ {
		st, _ = e.call("POST", "/api/products/claim", c, map[string]string{"code": "AAAA-AAAA-AAAA"})
		if st == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("percobaan kode berulang seharusnya kena batas (429)")
	}
}
