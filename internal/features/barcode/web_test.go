package barcode

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/naskung/api-Costbook/internal/features/ai"
)

// fakeSearcher ตัวค้นเว็บปลอม จำคำค้นที่ได้รับไว้
type fakeSearcher struct {
	results  []ai.SearchResult
	err      error
	gotQuery ai.SearchQuery
}

func (f *fakeSearcher) Search(ctx context.Context, query ai.SearchQuery) ([]ai.SearchResult, error) {
	f.gotQuery = query
	return f.results, f.err
}

// fakeAsk AI ปลอม ตอบ answer เสมอ แล้วจำข้อความที่ส่งไปไว้ (asked = ถูกเรียกไหม)
type fakeAsk struct {
	answer   string
	err      error
	asked    bool
	gotInput string
}

func (f *fakeAsk) ask(ctx context.Context, system, input string, schema map[string]any) (string, error) {
	f.asked = true
	f.gotInput = input
	return f.answer, f.err
}

var snackResult = ai.SearchResult{Title: "ขนมทดสอบ 55 กรัม", URL: "https://shop.example/item", Content: "บาร์โค้ด 8850000000001 ขนมทดสอบ"}

// otherResult ผลค้นหาที่ไม่มีเลขบาร์โค้ดนี้ (อาจเป็นสินค้าอื่น)
var otherResult = ai.SearchResult{Title: "สบู่ทดสอบ 110 กรัม", URL: "https://shop.example/soap", Content: "สบู่สครับ ราคาพิเศษ"}

func TestNewWebFinder_NeedsBothKeys(t *testing.T) {
	ask := &fakeAsk{}
	if NewWebFinder(nil, ask.ask) != nil || NewWebFinder(&fakeSearcher{}, nil) != nil {
		t.Errorf("ไม่มีตัวค้นเว็บ หรือไม่มี AI ต้องได้ nil (ไม่ค้นเว็บ)")
	}
	if NewWebFinder(&fakeSearcher{}, ask.ask) == nil {
		t.Errorf("มีครบทั้งคู่ ต้องค้นเว็บได้")
	}
}

func TestWebFinder_Find(t *testing.T) {
	searcher := &fakeSearcher{results: []ai.SearchResult{snackResult}}
	ask := &fakeAsk{answer: `{"found":true,"name":" ขนมทดสอบ ","brand":"ทดสอบ","quantity":"55 กรัม"}`}

	got, err := NewWebFinder(searcher, ask.ask).Find(context.Background(), "8850000000001")
	if err != nil {
		t.Fatalf("ต้องไม่มี error ได้ %v", err)
	}
	want := Product{Code: "8850000000001", Name: "ขนมทดสอบ", Brand: "ทดสอบ", Quantity: "55 กรัม", Source: sourceWeb}
	if got != want {
		t.Errorf("ได้ %+v, ต้องได้ %+v", got, want)
	}
	if searcher.gotQuery.Text != "8850000000001" {
		t.Errorf("ต้องค้นด้วยเลขบาร์โค้ด ได้ %q", searcher.gotQuery.Text)
	}
	if !strings.Contains(ask.gotInput, "8850000000001") || !strings.Contains(ask.gotInput, "https://shop.example/item") {
		t.Errorf("ต้องส่งเลขบาร์โค้ด + ผลค้นเว็บให้ AI อ่าน ได้ %q", ask.gotInput)
	}
}

func TestWebFinder_Find_NotFound(t *testing.T) {
	tests := []struct {
		name      string
		results   []ai.SearchResult
		answer    string
		wantAsked bool
	}{
		{"ค้นเว็บไม่เจออะไรเลย ไม่ต้องถาม AI", nil, "", false},
		{"มีผลค้นหา แต่ไม่มีผลไหนมีเลขบาร์โค้ดนี้ ไม่ต้องถาม AI (กันได้ชื่อสินค้าอื่น)", []ai.SearchResult{otherResult}, `{"found":true,"name":"สบู่ทดสอบ","brand":"","quantity":""}`, false},
		{"AI ไม่แน่ใจ (found = false)", []ai.SearchResult{snackResult}, `{"found":false,"name":"","brand":"","quantity":""}`, true},
		{"AI บอกเจอแต่ไม่มีชื่อ", []ai.SearchResult{snackResult}, `{"found":true,"name":"  ","brand":"","quantity":""}`, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ask := &fakeAsk{answer: tt.answer}
			_, err := NewWebFinder(&fakeSearcher{results: tt.results}, ask.ask).Find(context.Background(), "8850000000001")
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("ต้องได้ ErrNotFound ได้ %v", err)
			}
			if ask.asked != tt.wantAsked {
				t.Errorf("ถาม AI = %v, ต้องเป็น %v", ask.asked, tt.wantAsked)
			}
		})
	}
}

func TestWebFinder_Find_Errors(t *testing.T) {
	tests := []struct {
		name     string
		searcher *fakeSearcher
		ask      *fakeAsk
	}{
		{"ค้นเว็บไม่ได้ (โควตาหมด / เน็ตหลุด)", &fakeSearcher{err: errors.New("tavily 432")}, &fakeAsk{}},
		{"AI ไม่ตอบ", &fakeSearcher{results: []ai.SearchResult{snackResult}}, &fakeAsk{err: errors.New("gemini busy")}},
		{"AI ตอบไม่ใช่ JSON", &fakeSearcher{results: []ai.SearchResult{snackResult}}, &fakeAsk{answer: "ไม่รู้"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewWebFinder(tt.searcher, tt.ask.ask).Find(context.Background(), "8850000000001")
			if err == nil || errors.Is(err, ErrNotFound) {
				t.Errorf("ต้องได้ error อื่นที่ไม่ใช่ ErrNotFound ได้ %v", err)
			}
		})
	}
}

func TestShorten(t *testing.T) {
	if got := shorten(" ขนมอร่อย ", 10); got != "ขนมอร่อย" {
		t.Errorf("สั้นกว่าที่ตัด ต้องได้เท่าเดิม (ตัดช่องว่าง) ได้ %q", got)
	}
	if got := shorten("ขนมอร่อยมาก", 3); got != "ขนม…" {
		t.Errorf("ต้องตัดเป็นตัวอักษร ไม่ตัดกลางตัวอักษรไทย ได้ %q", got)
	}
}

func TestWebFinder_Find_SendsOnlyResultsWithCode(t *testing.T) {
	ask := &fakeAsk{answer: `{"found":true,"name":"ขนมทดสอบ","brand":"","quantity":""}`}
	NewWebFinder(&fakeSearcher{results: []ai.SearchResult{otherResult, snackResult}}, ask.ask).Find(context.Background(), "8850000000001")
	if strings.Contains(ask.gotInput, "https://shop.example/soap") {
		t.Errorf("ผลที่ไม่มีเลขบาร์โค้ดนี้ ต้องไม่ส่งให้ AI อ่าน")
	}
	if !strings.Contains(ask.gotInput, "https://shop.example/item") {
		t.Errorf("ผลที่มีเลขบาร์โค้ดนี้ ต้องส่งให้ AI อ่าน")
	}
}
