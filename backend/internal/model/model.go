package model

// All geometry is integer micrometres; origin top-left. Pixels are derived only at render time.
type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}
type Geometry struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	Radius int `json:"radius"`
	Bleed  int `json:"bleed"`
	Safe   int `json:"safe"`
}

// SourceCrop is the trim region in oriented original artwork pixels, not micrometres.
// The full source image is retained so surrounding pixels can supply native bleed.
type SourceCrop struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func (c SourceCrop) ValidWithin(width, height int) bool {
	return c.X >= 0 && c.Y >= 0 && c.Width > 0 && c.Height > 0 &&
		c.X <= width && c.Y <= height && c.Width <= width-c.X && c.Height <= height-c.Y
}

type Side struct {
	Artwork       string      `json:"artwork"`
	White         string      `json:"white"`
	Varnish       string      `json:"varnish"`
	Fit           string      `json:"fit"`
	BleedMode     string      `json:"bleed_mode"`
	SourceCrop    *SourceCrop `json:"source_crop,omitempty"`
	WhiteMode     string      `json:"white_mode"`
	VarnishMode   string      `json:"varnish_mode"`
	WhiteInvert   bool        `json:"white_invert"`
	VarnishInvert bool        `json:"varnish_invert"`
}
type Card struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
	Front    Side   `json:"front"`
	Back     Side   `json:"back"`
}
type Profile struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Version        int    `json:"version"`
	PageWidth      int    `json:"page_width"`
	PageHeight     int    `json:"page_height"`
	Margin         int    `json:"margin"`
	Gap            int    `json:"gap"`
	Exclusions     []Rect `json:"exclusions"`
	Verified       bool   `json:"verified"`
	ReferenceAsset string `json:"reference_asset"`
	Registration   string `json:"registration,omitempty"`
	Jig            string `json:"jig,omitempty"`
	Notes          string `json:"notes"`
}
type Project struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Revision    int      `json:"revision"`
	Archived    bool     `json:"archived"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
	DefaultBack string   `json:"default_back"`
	Geometry    Geometry `json:"geometry"`
	Profile     Profile  `json:"profile"`
	DPI         int      `json:"dpi"`
	Flip        string   `json:"flip"`
	FrontOffset Point    `json:"front_offset"`
	BackOffset  Point    `json:"back_offset"`
	Cards       []Card   `json:"cards"`
}
type Asset struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Mime   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Size   int64  `json:"size"`
	Hash   string `json:"hash"`
}
type Placement struct {
	CardID   string `json:"card_id"`
	Copy     int    `json:"copy"`
	Slot     int    `json:"slot"`
	Front    Rect   `json:"front"`
	Back     Rect   `json:"back"`
	CutSheet int    `json:"cut_sheet,omitempty"`
	CutSlot  int    `json:"cut_slot,omitempty"`
}
type Sheet struct {
	Index      int         `json:"index"`
	Placements []Placement `json:"placements"`
}
type LayoutResult struct {
	Sheets    []Sheet `json:"sheets"`
	Capacity  int     `json:"capacity"`
	Columns   int     `json:"columns"`
	Rows      int     `json:"rows"`
	Reason    string  `json:"reason"`
	CutSheets []Sheet `json:"cut_sheets,omitempty"`
}
type Finding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	CardID   string `json:"card_id,omitempty"`
	Field    string `json:"field,omitempty"`
}
type Job struct {
	ID          string  `json:"id"`
	ProjectID   string  `json:"project_id"`
	Revision    int     `json:"revision"`
	Status      string  `json:"status"`
	Progress    float64 `json:"progress"`
	Message     string  `json:"message"`
	Error       string  `json:"error,omitempty"`
	CreatedAt   string  `json:"created_at"`
	DownloadURL string  `json:"download_url,omitempty"`
}

func DefaultProject() Project {
	return Project{Name: "Nuovo progetto", Geometry: Geometry{Width: 63000, Height: 88000, Radius: 3000, Bleed: 1000, Safe: 2000}, Profile: Profile{ID: "a4-draft", Name: "A4 · bozza senza crocini", Version: 1, PageWidth: 210000, PageHeight: 297000, Margin: 5000, Exclusions: []Rect{}}, DPI: 600, Flip: "long", Cards: []Card{}}
}
func DefaultSide() Side {
	return Side{Fit: "fill", BleedMode: "extend", WhiteMode: "empty", VarnishMode: "empty"}
}
