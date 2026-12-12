package engine

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func TestPrecutDXFClosedMillimetreContours(t *testing.T) {
	type vertex struct{ x, y, bulge float64 }
	for _, radius := range []int{0, 3000, 31500} {
		p := jigProject(12)
		p.Geometry.Radius = radius
		layout, err := Layout(p)
		if err != nil {
			t.Fatal(err)
		}
		p.Profile = model.Profile{PageWidth: 210000, PageHeight: 297000}
		for _, sheet := range layout.CutSheets {
			lines := strings.Split(strings.TrimSpace(precutDXF(p, sheet)), "\n")
			if len(lines)%2 != 0 {
				t.Fatal("invalid DXF group pairs")
			}
			var contours [][]vertex
			var current []vertex
			kind := ""
			closed := false
			for i := 0; i < len(lines); i += 2 {
				code, value := lines[i], lines[i+1]
				if code == "0" {
					kind = value
					switch kind {
					case "POLYLINE":
						current = nil
						closed = false
					case "VERTEX":
						current = append(current, vertex{})
					case "SEQEND":
						if !closed {
							t.Fatal("open cutting path")
						}
						contours = append(contours, current)
					}
					continue
				}
				if kind == "POLYLINE" && code == "70" {
					closed = value == "1"
				}
				if kind != "VERTEX" || (code != "10" && code != "20" && code != "42") {
					continue
				}
				n, err := strconv.ParseFloat(value, 64)
				if err != nil {
					t.Fatal(err)
				}
				v := &current[len(current)-1]
				switch code {
				case "10":
					v.x = n
				case "20":
					v.y = n
				case "42":
					v.bulge = n
				}
			}
			if len(contours) != len(sheet.Placements) {
				t.Fatal("missing or extra card contours")
			}
			for index, contour := range contours {
				r := sheet.Placements[index].Front
				minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
				arcs, signedArea := 0, 0.0
				for i, v := range contour {
					next := contour[(i+1)%len(contour)]
					minX, minY, maxX, maxY = math.Min(minX, v.x), math.Min(minY, v.y), math.Max(maxX, v.x), math.Max(maxY, v.y)
					chord := math.Hypot(next.x-v.x, next.y-v.y)
					if chord == 0 {
						t.Fatal("duplicate zero-length segment")
					}
					signedArea += v.x*next.y - next.x*v.y
					if v.bulge != 0 {
						arcs++
						angle := 4 * math.Atan(v.bulge)
						actualRadius := chord / (2 * math.Sin(angle/2))
						if math.Abs(angle-math.Pi/2) > 1e-10 || math.Abs(actualRadius-float64(radius)/1000) > 1e-8 {
							t.Fatal("incorrect corner arc")
						}
					}
				}
				expectedArcs := 4
				if radius == 0 {
					expectedArcs = 0
				}
				if arcs != expectedArcs || signedArea <= 0 {
					t.Fatal("incorrect arc count or winding")
				}
				want := []float64{float64(r.X) / 1000, float64(297000-r.Y-r.Height) / 1000, float64(r.X+r.Width) / 1000, float64(297000-r.Y) / 1000}
				for i, got := range []float64{minX, minY, maxX, maxY} {
					if math.Abs(got-want[i]) > 1e-8 {
						t.Fatalf("wrong cut bounds: got %v want %v", []float64{minX, minY, maxX, maxY}, want)
					}
				}
			}
		}
	}
}
