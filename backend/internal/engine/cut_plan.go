package engine

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

// CutDevice identifies a host-local device, not a server-side network address.
type CutDevice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Transport string `json:"transport"`
}

type CutSettings struct {
	Speed  int    `json:"speed"`
	Force  int    `json:"force"`
	Depth  int    `json:"depth"`
	Passes int    `json:"passes"`
	Tool   string `json:"tool"`
	Mat    string `json:"mat"`
}

// CutPayload is the complete, immutable wire plan. Coordinates are A4 top-left mm.
type CutPayload struct {
	SchemaVersion int            `json:"schema_version"`
	ProjectID     string         `json:"project_id"`
	Revision      int            `json:"revision"`
	CutSheet      int            `json:"cut_sheet"`
	PageWidthMM   int            `json:"page_width_mm"`
	PageHeightMM  int            `json:"page_height_mm"`
	Registration  bool           `json:"registration"`
	Device        CutDevice      `json:"device"`
	Settings      CutSettings    `json:"settings"`
	Paths         [][][2]float64 `json:"paths"`
}

var bluetoothCutAddress = regexp.MustCompile(`^(?:[0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)

func ValidateCutDevice(d CutDevice) error {
	if d.Transport != "ble" && d.Transport != "bluetooth" {
		return fmt.Errorf("transport must be ble or bluetooth")
	}
	if strings.TrimSpace(d.ID) != d.ID || d.ID == "" || len(d.ID) > 256 || len(d.Name) > 256 || !utf8.ValidString(d.ID) || !utf8.ValidString(d.Name) {
		return fmt.Errorf("device identifier and name must be bounded UTF-8 strings")
	}
	if d.Transport == "bluetooth" && !bluetoothCutAddress.MatchString(d.ID) {
		return fmt.Errorf("RFCOMM requires an explicitly paired Bluetooth MAC address")
	}
	for _, text := range []string{d.ID, d.Name} {
		if strings.IndexFunc(text, unicode.IsControl) >= 0 {
			return fmt.Errorf("device strings cannot contain control characters")
		}
	}
	return nil
}

func ValidateCutSettings(s CutSettings) error {
	if s.Speed < 1 || s.Speed > 10 || s.Force < 1 || s.Force > 33 || s.Depth < 0 || s.Depth > 10 || s.Passes < 1 || s.Passes > 10 {
		return fmt.Errorf("cut settings require speed 1..10, force 1..33, depth 0..10 and passes 1..10")
	}
	if s.Mat != "cameo_12x12" || (s.Tool != "autoblade" && s.Tool != "pen") || (s.Tool == "pen" && s.Depth != 0) {
		return fmt.Errorf("only holder-1 autoblade or depth-zero pen on cameo_12x12 is supported")
	}
	return nil
}

// BuildCutPlan uses only saved jig geometry and the requested CutSheets entry.
// Printing offsets, guides, artwork and unused slots never enter a cut plan.
func BuildCutPlan(p model.Project, sheet int, device CutDevice, settings CutSettings) (CutPayload, error) {
	plan := CutPayload{SchemaVersion: 1, ProjectID: p.ID, Revision: p.Revision, CutSheet: sheet, PageWidthMM: 210, PageHeightMM: 297, Device: device, Settings: settings}
	if p.Profile.Jig == "" || p.Archived {
		return plan, fmt.Errorf("cutting requires a current, non-archived jig pre-cut project")
	}
	if _, err := uuid.Parse(p.ID); err != nil || p.Revision < 1 {
		return plan, fmt.Errorf("cutting requires a saved project and revision")
	}
	if err := ValidateCutDevice(device); err != nil {
		return plan, err
	}
	if err := ValidateCutSettings(settings); err != nil {
		return plan, err
	}
	layout, err := Layout(p)
	if err != nil {
		return plan, err
	}
	if sheet < 1 || sheet > len(layout.CutSheets) {
		return plan, fmt.Errorf("cut_sheet does not identify a populated A4 cut sheet")
	}
	placements := layout.CutSheets[sheet-1].Placements
	plan.Paths = make([][][2]float64, 0, len(placements))
	for _, placement := range placements {
		r := placement.Front
		if r.Width != p.Geometry.Width || r.Height != p.Geometry.Height || r.X < 0 || r.Y < 0 || r.Width > 210000 || r.Height > 297000 || r.X > 210000-r.Width || r.Y > 297000-r.Height {
			return plan, fmt.Errorf("cut rectangle is outside A4")
		}
		plan.Paths = append(plan.Paths, roundedCutPolyline(r, p.Geometry.Radius))
	}
	return plan, ValidateCutPayload(plan)
}

func roundedCutPolyline(rect model.Rect, radius int) [][2]float64 {
	x, y := float64(rect.X)/1000, float64(rect.Y)/1000
	w, h, r := float64(rect.Width)/1000, float64(rect.Height)/1000, float64(radius)/1000
	if radius == 0 {
		return [][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}, {x, y}}
	}
	// Sagitta r*(1-cos(theta/2)) <= 0.009 mm, below the 0.01 mm limit.
	n := max(1, int(math.Ceil((math.Pi/2)/(2*math.Acos(1-math.Min(0.009/r, 1))))))
	path := make([][2]float64, 0, 4*(n+1)+1)
	appendPoint := func(point [2]float64) {
		if len(path) == 0 || path[len(path)-1] != point {
			path = append(path, point)
		}
	}
	appendPoint([2]float64{x + r, y})
	corners := []struct {
		cx, cy, start float64
		tangent, end  [2]float64
	}{
		{x + w - r, y + r, -math.Pi / 2, [2]float64{x + w - r, y}, [2]float64{x + w, y + r}},
		{x + w - r, y + h - r, 0, [2]float64{x + w, y + h - r}, [2]float64{x + w - r, y + h}},
		{x + r, y + h - r, math.Pi / 2, [2]float64{x + r, y + h}, [2]float64{x, y + h - r}},
		{x + r, y + r, math.Pi, [2]float64{x, y + r}, [2]float64{x + r, y}},
	}
	for _, corner := range corners {
		appendPoint(corner.tangent)
		for step := 1; step < n; step++ {
			a := corner.start + (math.Pi/2)*float64(step)/float64(n)
			appendPoint([2]float64{corner.cx + r*math.Cos(a), corner.cy + r*math.Sin(a)})
		}
		appendPoint(corner.end)
	}
	return path
}

// ValidateCutPayload bounds the generated wire representation before persistence.
func ValidateCutPayload(p CutPayload) error {
	if p.SchemaVersion != 1 || p.PageWidthMM != 210 || p.PageHeightMM != 297 || p.Registration || p.Revision < 1 || p.CutSheet < 1 {
		return fmt.Errorf("unsupported cut payload schema or page")
	}
	if _, err := uuid.Parse(p.ProjectID); err != nil {
		return fmt.Errorf("invalid cut project ID")
	}
	if err := ValidateCutDevice(p.Device); err != nil {
		return err
	}
	if err := ValidateCutSettings(p.Settings); err != nil {
		return err
	}
	if len(p.Paths) < 1 || len(p.Paths) > 9 {
		return fmt.Errorf("cut plan requires 1..9 paths")
	}
	total := 0
	for _, path := range p.Paths {
		if len(path) < 5 || len(path) > 1024 || path[0] != path[len(path)-1] {
			return fmt.Errorf("cut paths must be bounded closed polylines")
		}
		total += len(path)
		for _, point := range path {
			if math.IsNaN(point[0]) || math.IsNaN(point[1]) || math.IsInf(point[0], 0) || math.IsInf(point[1], 0) || point[0] < 0 || point[0] > 210 || point[1] < 0 || point[1] > 297 {
				return fmt.Errorf("cut coordinates must be finite and inside A4")
			}
		}
	}
	if total > 8192 {
		return fmt.Errorf("cut plan exceeds point limit")
	}
	return nil
}
