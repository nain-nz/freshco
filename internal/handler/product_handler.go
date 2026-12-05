package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"freshco/internal/service"
)

type ProductHandler struct {
	products *service.ProductService
	payments *service.PaymentService
}

func NewProductHandler(p *service.ProductService, pay *service.PaymentService) *ProductHandler {
	return &ProductHandler{products: p, payments: pay}
}

type codeRequest struct {
	Code string `json:"code"`
}

// POST /api/products/claim  {"code": "ABCD-EFGH-JKLM"}  -> user menjadi owner
func (h *ProductHandler) Claim(c *gin.Context) {
	var req codeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badJSON(c)
		return
	}
	mp, err := h.products.Claim(c.GetInt("user_id"), req.Code)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"product": mp})
}

// tagihan (owner)

// GET /api/products/:pid/billing
// Produk yang baru diklaim langsung mendapat satu tagihan seharga produk (tanpa DP/cicilan).
func (h *ProductHandler) Billing(c *gin.Context) {
	pid := c.GetInt("product_id")
	if err := h.payments.EnsureOrder(c.GetInt("user_id"), pid); err != nil {
		fail(c, err)
		return
	}
	v, err := h.payments.Billing(pid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

func payID(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("payid"))
	if err != nil {
		fail(c, service.NewValidationError("id tagihan tidak valid"))
		return 0, false
	}
	return id, true
}

// POST /api/products/:pid/payments/:payid/pay  -> QRIS (qr_string, expires_at, seconds_left); QR yang masih berlaku dipakai ulang
func (h *ProductHandler) Pay(c *gin.Context) {
	id, ok := payID(c)
	if !ok {
		return
	}
	res, err := h.payments.Pay(c.GetInt("user_id"), c.GetInt("product_id"), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// POST /api/products/:pid/payments/:payid/check  -> tanya status ke penyedia QRIS
func (h *ProductHandler) Check(c *gin.Context) {
	id, ok := payID(c)
	if !ok {
		return
	}
	st, err := h.payments.Check(c.GetInt("product_id"), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": st})
}
