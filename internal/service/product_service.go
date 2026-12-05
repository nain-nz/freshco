package service

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"freshco/internal/config"
	"freshco/internal/model"
)

type ProductService struct {
	db      *sql.DB
	cfg     config.Config
	limiter *attemptLimiter
}

func NewProductService(db *sql.DB, cfg config.Config) *ProductService {
	return &ProductService{db: db, cfg: cfg, limiter: newAttemptLimiter(8, 10*time.Minute)}
}

func isDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// ======================= admin =======================

// Create membuat produk baru: serial + kode klaim + 11 pengaturan bawaan.
// Kode klaim hanya dikembalikan di sini (di database hanya hash-nya).
func (s *ProductService) Create() (*model.Product, string, error) {
	for try := 0; try < 5; try++ {
		sn, err := randomCode(6)
		if err != nil {
			return nil, "", err
		}
		serial := "FC-" + sn
		raw, err := randomCode(claimCodeLen)
		if err != nil {
			return nil, "", err
		}
		p, err := s.insertProduct(serial, hashCode(raw))
		if isDuplicate(err) {
			continue // serial atau hash bentrok (sangat jarang), coba lagi
		}
		if err != nil {
			return nil, "", err
		}
		return p, formatCode(raw), nil
	}
	return nil, "", errors.New("gagal membuat serial unik")
}

func (s *ProductService) insertProduct(serial, claimHash string) (*model.Product, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	now := time.Now()
	res, err := tx.Exec(
		"INSERT INTO products (serial, claim_hash, status, created_at) VALUES (?, ?, 'available', ?)",
		serial, claimHash, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	for _, kv := range model.DefaultSettings {
		if _, err := tx.Exec(
			"INSERT INTO settings (product_id, `key`, `value`) VALUES (?, ?, ?)", id, kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &model.Product{ID: int(id), Serial: serial, Status: model.StatusAvailable, CreatedAt: now}, nil
}

// ResetClaimCode membuat kode klaim baru. Hanya untuk produk yang belum diklaim.
func (s *ProductService) ResetClaimCode(id int) (string, error) {
	raw, err := randomCode(claimCodeLen)
	if err != nil {
		return "", err
	}
	res, err := s.db.Exec(
		"UPDATE products SET claim_hash = ? WHERE id = ? AND status = 'available'", hashCode(raw), id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var cnt int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM products WHERE id = ?", id).Scan(&cnt); err != nil {
			return "", err
		}
		if cnt == 0 {
			return "", ErrNotFound
		}
		return "", NewValidationError("produk sudah diklaim, kode klaim tidak bisa direset")
	}
	return formatCode(raw), nil
}

// SetStatus: admin menyuspend atau mengaktifkan produk yang sudah diklaim.
func (s *ProductService) SetStatus(id int, status string) error {
	if status != model.StatusActive && status != model.StatusSuspended {
		return NewValidationError("status harus active atau suspended")
	}
	res, err := s.db.Exec(
		"UPDATE products SET status = ? WHERE id = ? AND claimed_at IS NOT NULL", status, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var st string
		err := s.db.QueryRow("SELECT status FROM products WHERE id = ? AND claimed_at IS NOT NULL", id).Scan(&st)
		if errors.Is(err, sql.ErrNoRows) {
			return NewValidationError("produk belum diklaim atau tidak ditemukan")
		}
		return err // sudah berstatus sama: tidak dianggap error
	}
	return nil
}

// Delete menghapus produk yang BELUM diklaim (salah buat / stiker batal dipakai).
// Produk yang sudah dimiliki tidak bisa dihapus.
func (s *ProductService) Delete(id int) error {
	res, err := s.db.Exec("DELETE FROM products WHERE id = ? AND status = 'available'", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var cnt int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM products WHERE id = ?", id).Scan(&cnt); err != nil {
		return err
	}
	if cnt == 0 {
		return ErrNotFound
	}
	return NewValidationError("produk sudah dimiliki, tidak bisa dihapus")
}

const adminSelect = `
SELECT p.id, p.serial, p.status, p.claimed_at, p.created_at,
       u.id, u.username, u.email,
       COALESCE((SELECT COUNT(*) FROM payments y WHERE y.order_id = o.id AND y.status = 'paid'), 0),
       COALESCE((SELECT COUNT(*) FROM payments y WHERE y.order_id = o.id), 0)
FROM products p
LEFT JOIN users u ON u.id = p.owner_id
LEFT JOIN orders o ON o.product_id = p.id `

func (s *ProductService) adminQuery(where string, args ...any) ([]model.AdminProduct, error) {
	rows, err := s.db.Query(adminSelect+where+" ORDER BY p.id DESC LIMIT 200", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []model.AdminProduct{}
	for rows.Next() {
		var a model.AdminProduct
		var claimed sql.NullTime
		var oid sql.NullInt64
		var oname, omail sql.NullString
		if err := rows.Scan(&a.ID, &a.Serial, &a.Status, &claimed, &a.CreatedAt,
			&oid, &oname, &omail, &a.PaidCount, &a.PaymentCount); err != nil {
			return nil, err
		}
		if claimed.Valid {
			t := claimed.Time
			a.ClaimedAt = &t
		}
		if oid.Valid {
			id := int(oid.Int64)
			a.OwnerID = &id
			a.OwnerUsername = &oname.String
			a.OwnerEmail = &omail.String
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AdminList: semua produk, bisa dicari lewat serial / username / email pemilik.
func (s *ProductService) AdminList(q string) ([]model.AdminProduct, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return s.adminQuery("")
	}
	like := "%" + q + "%"
	return s.adminQuery("WHERE p.serial LIKE ? OR u.username LIKE ? OR u.email LIKE ?", like, like, like)
}

func (s *ProductService) AdminGet(id int) (*model.AdminProduct, error) {
	list, err := s.adminQuery("WHERE p.id = ?", id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// ======================= kepemilikan =======================

// Membership mengecek apakah user adalah pemilik produk, dan mengembalikan status produk.
// Role selalu "owner" (dipertahankan agar cocok dengan middleware.ProductMember).
// ErrForbidden kalau user bukan pemilik produk itu.
func (s *ProductService) Membership(userID, pid int) (role, status string, err error) {
	err = s.db.QueryRow(
		"SELECT status FROM products WHERE id = ? AND owner_id = ?", pid, userID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrForbidden
	}
	return model.RoleOwner, status, err
}

// MyProduct = produk user (nil kalau belum punya). Dipakai /api/me.
func (s *ProductService) MyProduct(userID int) (*model.MyProduct, error) {
	var mp model.MyProduct
	err := s.db.QueryRow(
		"SELECT id, serial, status FROM products WHERE owner_id = ? ORDER BY claimed_at LIMIT 1", userID).
		Scan(&mp.ID, &mp.Serial, &mp.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	mp.Role = model.RoleOwner
	return &mp, nil
}

func (s *ProductService) hasProduct(q interface {
	QueryRow(string, ...any) *sql.Row
}, userID int) (bool, error) {
	var n int
	err := q.QueryRow("SELECT COUNT(*) FROM products WHERE owner_id = ?", userID).Scan(&n)
	return n > 0, err
}

// Claim: user memasukkan kode klaim dari stiker box dan menjadi owner.
// Satu user hanya boleh punya satu produk (aturan layanan, bukan constraint database).
func (s *ProductService) Claim(userID int, code string) (*model.MyProduct, error) {
	if !s.limiter.Allow(userID) {
		return nil, ErrTooMany
	}
	norm := normalizeCode(code)
	if len(norm) != claimCodeLen {
		return nil, ErrCodeInvalid
	}
	if has, err := s.hasProduct(s.db, userID); err != nil {
		return nil, err
	} else if has {
		return nil, ErrHasProduct
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var pid int
	err = tx.QueryRow(
		"SELECT id FROM products WHERE claim_hash = ? AND status = 'available' FOR UPDATE",
		hashCode(norm)).Scan(&pid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCodeInvalid
	}
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if _, err := tx.Exec(
		"UPDATE products SET owner_id = ?, status = 'pending_payment', claimed_at = ? WHERE id = ?",
		userID, now, pid); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.MyProduct(userID)
}
