package barcode

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/naskung/api-Costbook/internal/features/ai"
)

// webSnippetLimit ตัดเนื้อหาแต่ละผลค้นหาไม่เกินเท่านี้ตัวอักษร (ส่งให้ AI อ่านพอรู้ว่าเป็นสินค้าอะไร ไม่เปลืองโควตา)
const webSnippetLimit = 500

// webPrompt คำสั่งให้ AI อ่านผลค้นเว็บแล้วบอกว่าเลขบาร์โค้ดนี้คือสินค้าอะไร (ห้ามเดา)
const webPrompt = `คุณช่วยร้านค้าในไทยหาชื่อสินค้าจากเลขบาร์โค้ด อ่านผลค้นเว็บที่ให้มา แล้วตอบว่าเลขนี้คือสินค้าอะไร
- found = true เฉพาะเมื่อผลค้นหาบอกชัดว่าเลขบาร์โค้ดนี้ตรงกับสินค้านั้น ถ้าไม่แน่ใจ หรือผลค้นหาเป็นสินค้าอื่น ตอบ found = false
- ใช้เฉพาะข้อมูลในผลค้นหา ห้ามเดาจากความรู้ของตัวเอง
- name = ชื่อสินค้าแบบที่ขายในไทย (มีชื่อไทยใช้ชื่อไทย) ไม่ใส่ราคา / ชื่อร้าน / คำโฆษณา
- brand = ยี่ห้อ, quantity = ขนาด / ปริมาณ เช่น 600 มล. หรือ 55 กรัม (ไม่รู้ = "")`

// webSchema รูปแบบ JSON ที่ให้ AI ตอบ
var webSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"found":    map[string]any{"type": "boolean"},
		"name":     map[string]any{"type": "string"},
		"brand":    map[string]any{"type": "string"},
		"quantity": map[string]any{"type": "string"},
	},
	"required": []string{"found", "name", "brand", "quantity"},
}

// webAnswer คำตอบของ AI ตาม webSchema
type webAnswer struct {
	Found    bool   `json:"found"`
	Name     string `json:"name"`
	Brand    string `json:"brand"`
	Quantity string `json:"quantity"`
}

type webFinder struct {
	searcher ai.WebSearcher
	ask      ai.JSONAsker
}

// NewWebFinder หาชื่อสินค้าโดยค้นเว็บ (Tavily ฟรี 1,000 ครั้ง / เดือน ใช้ร่วมกับเช็คราคาตลาด) แล้วให้ Gemini ฟรีอ่านผล
// ไม่มี key ตัวใดตัวหนึ่ง = nil (ไม่ค้นเว็บ ใช้แค่ Open Food Facts)
func NewWebFinder(searcher ai.WebSearcher, ask ai.JSONAsker) Finder {
	if searcher == nil || ask == nil {
		return nil
	}
	return &webFinder{searcher: searcher, ask: ask}
}

// Find ค้นเว็บด้วยเลขบาร์โค้ด → เอาเฉพาะผลที่มีเลขนี้จริง → ส่งให้ AI อ่าน
// ไม่มีผลไหนมีเลขนี้ / AI ไม่แน่ใจ = ErrNotFound (ไม่ถาม AI → ไม่เปลืองโควตา ไม่ได้ชื่อสินค้าผิด)
func (w *webFinder) Find(ctx context.Context, code string) (Product, error) {
	results, err := w.searcher.Search(ctx, ai.SearchQuery{Text: code})
	if err != nil {
		return Product{}, err
	}
	matched := resultsWithCode(results, code)
	if len(matched) == 0 {
		return Product{}, ErrNotFound
	}

	answer, err := w.ask(ctx, webPrompt, webInput(code, matched), webSchema)
	if err != nil {
		return Product{}, err
	}
	return webProduct(code, answer)
}

// resultsWithCode เฉพาะผลค้นหาที่มีเลขบาร์โค้ดนี้อยู่จริง (ชื่อหน้า / เนื้อหา / ลิงก์)
// ลองแล้ว (2026-11-21): ค้นเลขเดียวกัน 2 ครั้งได้ผลคนละชุด และผลอันดับแรกที่ไม่มีเลขนี้อาจเป็นสินค้าอื่น → ไม่ให้ AI เดาจากผลแบบนั้น
func resultsWithCode(results []ai.SearchResult, code string) []ai.SearchResult {
	var matched []ai.SearchResult
	for _, result := range results {
		if strings.Contains(result.Title+" "+result.Content+" "+result.URL, code) {
			matched = append(matched, result)
		}
	}
	return matched
}

// webInput ข้อความที่ส่งให้ AI: เลขบาร์โค้ด + ผลค้นเว็บทีละรายการ (ชื่อหน้า / ลิงก์ / เนื้อหาบางส่วน)
func webInput(code string, results []ai.SearchResult) string {
	var text strings.Builder
	fmt.Fprintf(&text, "เลขบาร์โค้ด: %s\n\nผลค้นเว็บ:\n", code)
	for _, result := range results {
		fmt.Fprintf(&text, "- %s\n  %s\n  %s\n", result.Title, result.URL, shorten(result.Content, webSnippetLimit))
	}
	return text.String()
}

// webProduct แปลงคำตอบของ AI เป็น Product — ไม่เจอ / ไม่มีชื่อ = ErrNotFound / ตอบไม่ใช่ JSON = error
func webProduct(code, answer string) (Product, error) {
	var found webAnswer
	err := json.Unmarshal([]byte(answer), &found)
	if err != nil {
		return Product{}, err
	}
	name := strings.TrimSpace(found.Name)
	if !found.Found || name == "" {
		return Product{}, ErrNotFound
	}
	return Product{
		Code:     code,
		Name:     name,
		Brand:    strings.TrimSpace(found.Brand),
		Quantity: strings.TrimSpace(found.Quantity),
		Source:   sourceWeb,
	}, nil
}

// shorten ตัดข้อความไม่เกิน limit ตัวอักษร (นับเป็นตัวอักษร ไม่ตัดกลางตัวอักษรไทย)
func shorten(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}
