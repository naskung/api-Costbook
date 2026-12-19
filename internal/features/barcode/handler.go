package barcode

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/naskung/api-Costbook/internal/helpers"
)

// lookupTimeout รอรวมทุกแหล่งนานสุดเท่านี้ (ผู้ใช้รออยู่หน้าฟอร์ม) เกินแล้วบอกว่าหาไม่ได้ตอนนี้
// Open Food Facts ไม่ถึง 1 วินาที + ค้นเว็บ ~1 วินาที + Gemini รุ่นละไม่เกิน 10 วินาที (3 รุ่น)
const lookupTimeout = 40 * time.Second

type Handler struct {
	finders []Finder
}

// NewHandler finders = แหล่งที่ถามตามลำดับ เจอที่ไหนก่อนใช้ที่นั่น / ตัวที่เป็น nil (ไม่มี key) ข้ามไป
func NewHandler(finders ...Finder) *Handler {
	var usable []Finder
	for _, finder := range finders {
		if finder != nil {
			usable = append(usable, finder)
		}
	}
	return &Handler{finders: usable}
}

// RegisterRoutes ต่อ route หาข้อมูลสินค้าจากบาร์โค้ดเข้ากับกลุ่ม /api/v1 (ต้อง login)
func (h *Handler) RegisterRoutes(api gin.IRouter, authRequired gin.HandlerFunc) {
	api.GET("/barcodes/:code", authRequired, h.Get)
}

// Get GET /api/v1/barcodes/8850124003850 → ชื่อ / ยี่ห้อ / ขนาด ไว้กรอกฟอร์มสินค้าให้
// ถาม Open Food Facts ก่อน → ไม่เจอค่อยค้นเว็บ / เลขไม่ใช่บาร์โค้ด 400 / ไม่เจอทุกแหล่ง 404 / ต่อไม่ได้ 502
func (h *Handler) Get(c *gin.Context) {
	code := c.Param("code")
	if !isBarcode(code) {
		helpers.WriteError(c, http.StatusBadRequest, "barcode_invalid")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), lookupTimeout)
	defer cancel()
	product, err := h.find(ctx, code)
	if errors.Is(err, ErrNotFound) {
		helpers.WriteError(c, http.StatusNotFound, "barcode_not_found")
		return
	}
	if err != nil {
		helpers.WriteError(c, http.StatusBadGateway, "barcode_lookup_failed")
		return
	}
	c.JSON(http.StatusOK, product)
}

// find ถามทีละแหล่งตามลำดับ เจอแล้วหยุด / แหล่งไหนต่อไม่ได้ ก็ยังถามแหล่งถัดไป
// ไม่เจอทุกแหล่ง = ErrNotFound / มีแหล่งที่ต่อไม่ได้ = error นั้น (บอกผู้ใช้ว่าหาไม่ได้ตอนนี้ ไม่ใช่ไม่มีสินค้านี้)
func (h *Handler) find(ctx context.Context, code string) (Product, error) {
	failure := ErrNotFound
	for _, finder := range h.finders {
		product, err := finder.Find(ctx, code)
		if err == nil {
			return product, nil
		}
		if !errors.Is(err, ErrNotFound) {
			// ไม่ใช่ความผิดของเรา / ผู้ใช้ → log ไว้ดู แต่ไม่ส่งรายละเอียดให้ client
			slog.Error("หาข้อมูลบาร์โค้ดไม่สำเร็จ", "code", code, "error", err)
			failure = err
		}
	}
	return Product{}, failure
}
