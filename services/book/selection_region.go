package book

// SelectionRegion contains text rectangles in displayed page percentages (0–100).
type SelectionRegion struct {
	Page  int          `json:"page"`
	Rects [][4]float64 `json:"rects"`
}
