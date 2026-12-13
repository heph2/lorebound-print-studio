package engine

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func cutPlanProject(quantity int) model.Project {
	p := jigProject(quantity)
	p.ID, p.Revision = "b7f4bca7-78f3-4f2e-956e-1b9f1c79b922", 7
	return p
}

func cutPlanDevice() CutDevice {
	return CutDevice{ID: "local-ble-uuid", Name: "CAMEO5", Transport: "ble"}
}
func cutPlanSettings() CutSettings {
	return CutSettings{Speed: 3, Force: 10, Depth: 3, Passes: 1, Tool: "autoblade", Mat: "cameo_12x12"}
}

func TestCutPlanUsesOnlyRequestedPartialCutSheet(t *testing.T) {
	p := cutPlanProject(12)
	p.FrontOffset, p.BackOffset = model.Point{X: 100, Y: -100}, model.Point{X: 200, Y: -200}
	layout, err := Layout(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []int{1, 2} {
		plan, err := BuildCutPlan(p, sheet, cutPlanDevice(), cutPlanSettings())
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Paths) != len(layout.CutSheets[sheet-1].Placements) {
			t.Fatalf("sheet %d cut unused blanks: %d", sheet, len(plan.Paths))
		}
		if plan.CutSheet != sheet || plan.PageWidthMM != 210 || plan.PageHeightMM != 297 || plan.Registration || plan.ProjectID != p.ID || plan.Revision != p.Revision {
			t.Fatalf("incorrect wire plan: %+v", plan)
		}
		for i, path := range plan.Paths {
			r := layout.CutSheets[sheet-1].Placements[i].Front
			minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for _, point := range path {
				minX = math.Min(minX, point[0])
				minY = math.Min(minY, point[1])
				maxX = math.Max(maxX, point[0])
				maxY = math.Max(maxY, point[1])
			}
			if minX != float64(r.X)/1000 || minY != float64(r.Y)/1000 || maxX != float64(r.X+r.Width)/1000 || maxY != float64(r.Y+r.Height)/1000 {
				t.Fatalf("path %d does not follow canonical A4 blank: %v", i, path)
			}
		}
		again, err := BuildCutPlan(p, sheet, cutPlanDevice(), cutPlanSettings())
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(plan)
		b, _ := json.Marshal(again)
		if string(a) != string(b) {
			t.Fatal("cut plan bytes are nondeterministic")
		}
		p.FrontOffset, p.BackOffset = model.Point{}, model.Point{}
		noOffsets, err := BuildCutPlan(p, sheet, cutPlanDevice(), cutPlanSettings())
		if err != nil || !reflect.DeepEqual(plan, noOffsets) {
			t.Fatal("print calibration altered cutting geometry", err)
		}
	}
}

func TestCutPlanClosedRoundedPolylineAccuracy(t *testing.T) {
	for _, radius := range []int{0, 1, 10, 100, 3000, 31500} {
		p := cutPlanProject(9)
		p.Geometry.Radius = radius
		plan, err := BuildCutPlan(p, 1, cutPlanDevice(), cutPlanSettings())
		if err != nil {
			t.Fatal(radius, err)
		}
		layout, _ := Layout(p)
		for i, path := range plan.Paths {
			if path[0] != path[len(path)-1] {
				t.Fatal("polyline is open")
			}
			r := layout.CutSheets[0].Placements[i].Front
			x, y, w, h, corner := float64(r.X)/1000, float64(r.Y)/1000, float64(r.Width)/1000, float64(r.Height)/1000, float64(radius)/1000
			if radius == 0 {
				expected := [][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}, {x, y}}
				if !reflect.DeepEqual(path, expected) {
					t.Fatal("square corners changed", path)
				}
			}
			area := 0.0
			for j := 1; j < len(path); j++ {
				a, b := path[j-1], path[j]
				if a == b {
					t.Fatal("duplicate adjacent cut points")
				}
				area += a[0]*b[1] - b[0]*a[1]
				// Signed distance to the exact rounded rectangle at chord midpoint.
				qx := math.Abs((a[0]+b[0])/2-(x+w/2)) - (w/2 - corner)
				qy := math.Abs((a[1]+b[1])/2-(y+h/2)) - (h/2 - corner)
				distance := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - corner
				if math.Abs(distance) > 0.0100000001 {
					t.Fatalf("radius %d chord deviates %.9f mm", radius, distance)
				}
			}
			if area <= 0 {
				t.Fatal("cut path is degenerate or changes winding")
			}
		}
	}
}

func TestCutPlanRejectsUnsafeSourcesAndSettings(t *testing.T) {
	changes := []struct {
		name   string
		change func(*model.Project)
	}{
		{"non-jig", func(p *model.Project) { p.Profile.Jig = "" }},
		{"unknown-jig", func(p *model.Project) { p.Profile.Jig = "custom" }},
		{"registration", func(p *model.Project) { p.Profile.Registration = "marks" }},
		{"archived", func(p *model.Project) { p.Archived = true }},
		{"unsaved", func(p *model.Project) { p.ID = "" }},
		{"revision", func(p *model.Project) { p.Revision = 0 }},
		{"overlapping bleed", func(p *model.Project) { p.Geometry.Bleed = 776 }},
		{"width", func(p *model.Project) { p.Geometry.Width++ }},
		{"negative-radius", func(p *model.Project) { p.Geometry.Radius = -1 }},
		{"oversized-radius", func(p *model.Project) { p.Geometry.Radius = 31501 }},
	}
	for _, tc := range changes {
		t.Run(tc.name, func(t *testing.T) {
			p := cutPlanProject(1)
			tc.change(&p)
			if _, err := BuildCutPlan(p, 1, cutPlanDevice(), cutPlanSettings()); err == nil {
				t.Fatal("unsafe source accepted")
			}
		})
	}
	for _, sheet := range []int{-1, 0, 3} {
		if _, err := BuildCutPlan(cutPlanProject(12), sheet, cutPlanDevice(), cutPlanSettings()); err == nil {
			t.Fatal("nonexistent cut sheet accepted", sheet)
		}
	}
	for _, mutate := range []func(*CutSettings){
		func(s *CutSettings) { s.Speed = 0 }, func(s *CutSettings) { s.Speed = 11 }, func(s *CutSettings) { s.Force = 0 }, func(s *CutSettings) { s.Force = 34 }, func(s *CutSettings) { s.Depth = -1 }, func(s *CutSettings) { s.Depth = 11 }, func(s *CutSettings) { s.Passes = 0 }, func(s *CutSettings) { s.Passes = 11 }, func(s *CutSettings) { s.Tool = "knife" }, func(s *CutSettings) { s.Tool = "pen" }, func(s *CutSettings) { s.Mat = "none" },
	} {
		settings := cutPlanSettings()
		mutate(&settings)
		if _, err := BuildCutPlan(cutPlanProject(1), 1, cutPlanDevice(), settings); err == nil {
			t.Fatal("unsafe settings accepted", settings)
		}
	}
	pen := cutPlanSettings()
	pen.Tool, pen.Depth = "pen", 0
	if _, err := BuildCutPlan(cutPlanProject(1), 1, cutPlanDevice(), pen); err != nil {
		t.Fatal("depth-zero pen rejected", err)
	}
	for _, device := range []CutDevice{{ID: "", Transport: "ble"}, {ID: "x", Transport: "usb"}, {ID: "\n", Transport: "ble"}, {ID: "x", Name: "bad\x00", Transport: "ble"}, {ID: "host-local-uuid", Transport: "bluetooth"}} {
		if _, err := BuildCutPlan(cutPlanProject(1), 1, device, cutPlanSettings()); err == nil {
			t.Fatal("unsafe device accepted", device)
		}
	}
	if _, err := BuildCutPlan(cutPlanProject(1), 1, CutDevice{ID: "AA:BB:CC:DD:EE:FF", Name: "CAMEO5", Transport: "bluetooth"}, cutPlanSettings()); err != nil {
		t.Fatal("explicit RFCOMM address rejected", err)
	}
}

func TestCutPayloadRejectsUnsafeWireGeometryAndSchema(t *testing.T) {
	base, err := BuildCutPlan(cutPlanProject(9), 1, cutPlanDevice(), cutPlanSettings())
	if err != nil {
		t.Fatal(err)
	}
	mutations := []func(*CutPayload){
		func(p *CutPayload) { p.SchemaVersion = 2 }, func(p *CutPayload) { p.PageWidthMM = 211 }, func(p *CutPayload) { p.PageHeightMM = 298 }, func(p *CutPayload) { p.Registration = true }, func(p *CutPayload) { p.Paths = nil },
		func(p *CutPayload) { p.Paths = append(p.Paths, p.Paths[0]) }, func(p *CutPayload) { p.Paths[0][0][0] = math.NaN() }, func(p *CutPayload) { p.Paths[0][0][1] = math.Inf(1) }, func(p *CutPayload) { p.Paths[0][1][0] = -0.001 }, func(p *CutPayload) { p.Paths[0][1][0] = 210.001 }, func(p *CutPayload) { p.Paths[0][1][1] = 297.001 }, func(p *CutPayload) { p.Paths[0] = p.Paths[0][:len(p.Paths[0])-1] },
		func(p *CutPayload) { p.Paths[0] = make([][2]float64, 1025) },
		func(p *CutPayload) {
			for i := range p.Paths {
				p.Paths[i] = make([][2]float64, 1024)
			}
		},
	}
	raw, _ := json.Marshal(base)
	for i, mutate := range mutations {
		var plan CutPayload
		if err := json.Unmarshal(raw, &plan); err != nil {
			t.Fatal(err)
		}
		mutate(&plan)
		if err := ValidateCutPayload(plan); err == nil {
			t.Fatal("unsafe wire mutation accepted", i)
		}
	}
}
