package barcode

// แหล่งที่หาเจอ (Flutter บอกผู้ใช้: จากการค้นเว็บ = AI อ่านมา อาจไม่ตรง ให้ตรวจก่อนบันทึก)
const (
	sourceOpenFoodFacts = "open_food_facts" // ฐานข้อมูลสินค้าฟรี
	sourceWeb           = "web"             // ค้นเว็บ (Tavily) แล้วให้ Gemini อ่านผล
)

// Product ข้อมูลสินค้าที่หาเจอจากเลขบาร์โค้ด (ไว้กรอกฟอร์มสินค้าให้ ไม่ได้บันทึกลง DB)
// name = ชื่อสินค้า (มีชื่อไทยใช้ชื่อไทยก่อน), brand = ยี่ห้อ, quantity = ขนาด เช่น "600 mL" (ไม่มี = "")
type Product struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Brand    string `json:"brand"`
	Quantity string `json:"quantity"`
	Source   string `json:"source"`
}
