package barcode

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/naskung/api-Costbook/internal/middleware"
	"github.com/naskung/api-Costbook/internal/utils"
)

const testSecret = "test-secret"

// fakeFinder ตัวหาปลอม ใช้แทน Open Food Facts ตอน test
type fakeFinder struct {
	product Product
	err     error
	gotCode string
}

func (f *fakeFinder) Find(ctx context.Context, code string) (Product, error) {
	f.gotCode = code
	return f.product, f.err
}

func sendRequest(finder Finder, path string, withToken bool) *httptest.ResponseRecorder {
	return send(NewHandler(finder), path, withToken)
}

// sendRequestTo ส่ง request (login แล้ว) ไปที่ handler ที่สร้างไว้เอง (หลายแหล่ง)
func sendRequestTo(handler *Handler, path string) *httptest.ResponseRecorder {
	return send(handler, path, true)
}

func send(handler *Handler, path string, withToken bool) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler.RegisterRoutes(router.Group("/api/v1"), middleware.Auth(testSecret))

	req := httptest.NewRequest(http.MethodGet, path, nil)
	if withToken {
		token, _ := utils.CreateToken("user-1", testSecret, time.Hour)
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestHandler_RequiresLogin(t *testing.T) {
	rec := sendRequest(&fakeFinder{}, "/api/v1/barcodes/8850124003850", false)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, ต้องได้ %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestHandler_Get(t *testing.T) {
	found := Product{Code: "8850124003850", Name: "Nestle Pure Life", Brand: "Nestlé", Quantity: "600 mL", Source: sourceOpenFoodFacts}
	tests := []struct {
		name       string
		code       string
		finder     *fakeFinder
		wantStatus int
		wantBody   string
	}{
		{"เจอสินค้า ได้ 200 + ชื่อ / ยี่ห้อ / ขนาด", "8850124003850", &fakeFinder{product: found}, http.StatusOK,
			`{"code":"8850124003850","name":"Nestle Pure Life","brand":"Nestlé","quantity":"600 mL","source":"open_food_facts"}`},
		{"ไม่เจอ ได้ 404", "8850000000001", &fakeFinder{err: ErrNotFound}, http.StatusNotFound, `{"error":"barcode_not_found"}`},
		{"Open Food Facts ล่ม ได้ 502", "8850124003850", &fakeFinder{err: errors.New("timeout")}, http.StatusBadGateway, `{"error":"barcode_lookup_failed"}`},
		{"รหัสที่ร้านตั้งเอง (ไม่ใช่บาร์โค้ด) ได้ 400 ไม่ไปถาม", "CF001", &fakeFinder{}, http.StatusBadRequest, `{"error":"barcode_invalid"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sendRequest(tt.finder, "/api/v1/barcodes/"+tt.code, true)
			if rec.Code != tt.wantStatus || rec.Body.String() != tt.wantBody {
				t.Errorf("ได้ %d %s, ต้องได้ %d %s", rec.Code, rec.Body.String(), tt.wantStatus, tt.wantBody)
			}
		})
	}
}

func TestHandler_Get_InvalidCodeDoesNotCallFinder(t *testing.T) {
	finder := &fakeFinder{}
	sendRequest(finder, "/api/v1/barcodes/abc", true)
	if finder.gotCode != "" {
		t.Errorf("เลขไม่ใช่บาร์โค้ด ต้องไม่ไปถามฐานข้อมูลภายนอก แต่ถามด้วย %q", finder.gotCode)
	}
}

func TestHandler_Get_TriesSourcesInOrder(t *testing.T) {
	fromWeb := Product{Code: "8850000000001", Name: "ขนมทดสอบ", Source: sourceWeb}
	down := errors.New("open food facts down")
	tests := []struct {
		name       string
		first      *fakeFinder
		second     *fakeFinder
		wantStatus int
		wantName   string
	}{
		{"แหล่งแรกไม่เจอ → ใช้ผลค้นเว็บ", &fakeFinder{err: ErrNotFound}, &fakeFinder{product: fromWeb}, http.StatusOK, "ขนมทดสอบ"},
		{"แหล่งแรกต่อไม่ได้ → ยังค้นเว็บต่อ", &fakeFinder{err: down}, &fakeFinder{product: fromWeb}, http.StatusOK, "ขนมทดสอบ"},
		{"แหล่งแรกต่อไม่ได้ + ค้นเว็บไม่เจอ → 502 (หาไม่ได้ตอนนี้)", &fakeFinder{err: down}, &fakeFinder{err: ErrNotFound}, http.StatusBadGateway, ""},
		{"ไม่เจอทุกแหล่ง → 404", &fakeFinder{err: ErrNotFound}, &fakeFinder{err: ErrNotFound}, http.StatusNotFound, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sendRequestTo(NewHandler(tt.first, nil, tt.second), "/api/v1/barcodes/8850000000001")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, ต้องได้ %d (body: %s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantName != "" && !strings.Contains(rec.Body.String(), tt.wantName) {
				t.Errorf("body = %s, ต้องมีชื่อ %q", rec.Body.String(), tt.wantName)
			}
		})
	}
}

func TestHandler_Get_StopsAtFirstFound(t *testing.T) {
	web := &fakeFinder{product: Product{Name: "จากเว็บ"}}
	sendRequestTo(NewHandler(&fakeFinder{product: Product{Name: "จากฐานข้อมูล"}}, web), "/api/v1/barcodes/8850124003850")
	if web.gotCode != "" {
		t.Errorf("แหล่งแรกเจอแล้ว ต้องไม่ค้นเว็บต่อ (เปลืองโควตา)")
	}
}
