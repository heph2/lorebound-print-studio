package engine

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/heph2/lorebound-print-studio/backend/internal/jig"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func jigProject(quantities ...int) model.Project {
	p := model.DefaultProject()
	p.Profile.Jig = jig.ID
	p.Profile.Registration = ""
	p.Profile.PageWidth, p.Profile.PageHeight = 324000, 107900
	p.Profile.Margin, p.Profile.Gap = 0, 0
	p.Geometry.Bleed = 0
	for i, quantity := range quantities {
		p.Cards = append(p.Cards, model.Card{ID: fmt.Sprintf("card-%d", i), Quantity: quantity, Front: model.DefaultSide(), Back: model.DefaultSide()})
	}
	return p
}

func TestJigLayoutMappingAndPartialBatches(t *testing.T) {
	for _, tc := range []struct {
		quantities []int
		batches    []int
		cuts       []int
	}{{[]int{4, 5}, []int{5, 4}, []int{9}}, {[]int{7, 5}, []int{5, 5, 2}, []int{9, 3}}} {
		t.Run(fmt.Sprint(tc.quantities), func(t *testing.T) {
			p := jigProject(tc.quantities...)
			layout, err := Layout(p)
			if err != nil {
				t.Fatal(err)
			}
			if layout.Capacity != 5 || layout.Columns != 5 || layout.Rows != 1 {
				t.Fatalf("incorrect jig capacity or explanation: %+v", layout)
			}
			if len(layout.Sheets) != len(tc.batches) || len(layout.CutSheets) != len(tc.cuts) {
				t.Fatalf("wrong batch/cut sheet count: %+v", layout)
			}
			checkIdentity := func(v model.Placement, n int) {
				t.Helper()
				card, copy := 0, n+1
				if n >= tc.quantities[0] {
					card, copy = 1, n-tc.quantities[0]+1
				}
				if v.CardID != fmt.Sprintf("card-%d", card) || v.Copy != copy || v.CutSheet != n/9+1 || v.CutSlot != n%9 {
					t.Fatalf("permuted identity at copy %d: %+v", n, v)
				}
			}
			n := 0
			for i, sheet := range layout.Sheets {
				if sheet.Index != i+1 || len(sheet.Placements) != tc.batches[i] {
					t.Fatalf("incorrect partial batch: %+v", sheet)
				}
				for slot, v := range sheet.Placements {
					checkIdentity(v, n)
					want := model.Rect{X: 1250 + slot*64550, Y: 13900, Width: 63000, Height: 88000}
					if v.Slot != slot || v.Front != want || v.Back != want {
						t.Fatalf("incorrect nominal pocket %d: %+v; want %+v", slot, v, want)
					}
					n++
				}
			}
			n = 0
			for i, sheet := range layout.CutSheets {
				if sheet.Index != i+1 || len(sheet.Placements) != tc.cuts[i] {
					t.Fatalf("incorrect partial cut sheet: %+v", sheet)
				}
				for slot, v := range sheet.Placements {
					checkIdentity(v, n)
					want := model.Rect{X: 7500 + slot%3*66000, Y: 13500 + slot/3*91000, Width: 63000, Height: 88000}
					if v.Slot != slot || v.Front != want || v.Back != want {
						t.Fatalf("incorrect blank %d: %+v; want %+v", slot, v, want)
					}
					printed := layout.Sheets[n/5].Placements[n%5]
					if printed.CardID != v.CardID || printed.Copy != v.Copy || printed.CutSheet != sheet.Index || printed.CutSlot != slot {
						t.Fatalf("loading map does not resolve to same blank: %+v vs %+v", printed, v)
					}
					n++
				}
			}
			again, err := Layout(p)
			if err != nil || !reflect.DeepEqual(layout, again) {
				t.Fatalf("nondeterministic layout: %v", err)
			}
		})
	}
}

func TestJigOffsetsKeepIndividualFlipAndCutDatums(t *testing.T) {
	for _, flip := range []string{"long", "short"} {
		t.Run(flip, func(t *testing.T) {
			p := jigProject(12)
			p.Flip = flip
			baseline, err := Layout(p)
			if err != nil {
				t.Fatal(err)
			}
			p.FrontOffset = model.Point{X: 300, Y: -300}
			p.BackOffset = model.Point{X: 125, Y: -25}
			p.Geometry.Radius = 0
			if err := ValidateRaster(p); err != nil {
				t.Fatalf("valid pocket-edge offset rejected on save: %v", err)
			}
			shifted, err := Layout(p)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(baseline.CutSheets, shifted.CutSheets) || shifted.Capacity != 5 {
				t.Fatal("print offsets altered the blank cut layout or dropped a pocket")
			}
			for i, batch := range shifted.Sheets {
				for j, v := range batch.Placements {
					f, b := baseline.Sheets[i].Placements[j].Front, baseline.Sheets[i].Placements[j].Back
					f.X += 300
					f.Y -= 300
					b.X += 125
					b.Y -= 25
					if v.Front != f || v.Back != b {
						t.Fatalf("front/back left their own pocket: %+v", v)
					}
				}
			}
		})
	}
}

func TestJigRejectsUnsafeConfigAtSaveAndLayout(t *testing.T) {
	cases := []struct {
		name   string
		change func(*model.Project)
	}{
		{"unknown jig", func(p *model.Project) { p.Profile.Jig = "client-supplied-pockets" }},
		{"registration conflict", func(p *model.Project) { p.Profile.Registration = "any-reference" }},
		{"canvas width", func(p *model.Project) { p.Profile.PageWidth++ }},
		{"canvas height", func(p *model.Project) { p.Profile.PageHeight-- }},
		{"card width", func(p *model.Project) { p.Geometry.Width-- }},
		{"card height", func(p *model.Project) { p.Geometry.Height++ }},
		{"bleed", func(p *model.Project) { p.Geometry.Bleed = 1 }},
		{"negative bleed", func(p *model.Project) { p.Geometry.Bleed = -1 }},
		{"negative radius", func(p *model.Project) { p.Geometry.Radius = -1 }},
		{"excess radius", func(p *model.Project) { p.Geometry.Radius = 31501 }},
		{"quantity zero", func(p *model.Project) { p.Cards[0].Quantity = 0 }},
		{"quantity limit", func(p *model.Project) { p.Cards[0].Quantity = 10001 }},
		{"total quantity limit", func(p *model.Project) { p.Cards = append(p.Cards, model.Card{ID: "second", Quantity: 10000}) }},
		{"empty ID", func(p *model.Project) { p.Cards[0].ID = "" }},
		{"duplicate ID", func(p *model.Project) { p.Cards = append(p.Cards, p.Cards[0]) }},
		{"fixed pocket exclusion", func(p *model.Project) { p.Profile.Exclusions = []model.Rect{{X: 1250, Y: 13900, Width: 1, Height: 1}} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := jigProject(1)
			tc.change(&p)
			if _, err := Layout(p); err == nil {
				t.Fatal("unsafe jig configuration accepted by layout")
			}
			if err := ValidateRaster(p); err == nil {
				t.Fatal("unsafe jig configuration accepted at save")
			}
		})
	}
	for _, side := range []string{"front", "back"} {
		for _, offset := range []model.Point{{X: -1}, {X: 301}, {Y: -301}, {Y: 1}, {X: int(^uint(0) >> 1)}, {Y: -int(^uint(0)>>1) - 1}} {
			t.Run(fmt.Sprintf("%s offset %+v", side, offset), func(t *testing.T) {
				p := jigProject(1)
				if side == "front" {
					p.FrontOffset = offset
				} else {
					p.BackOffset = offset
				}
				if _, err := Layout(p); err == nil {
					t.Fatal("unsafe offset silently dropped a fixed pocket")
				}
				if err := ValidateRaster(p); err == nil {
					t.Fatal("unsafe offset accepted at save")
				}
			})
		}
	}
}

func TestJigEmptyDraftAndPreflightSafety(t *testing.T) {
	p := jigProject()
	if err := ValidateRaster(p); err != nil {
		t.Fatalf("empty draft cannot be saved: %v", err)
	}
	layout, err := Layout(p)
	if err != nil || layout.Capacity != 5 || len(layout.Sheets) != 0 || len(layout.CutSheets) != 0 {
		t.Fatalf("incorrect empty draft layout: %+v, %v", layout, err)
	}
	findings := map[string]model.Finding{}
	for _, finding := range Preflight(p, nil) {
		findings[finding.Code] = finding
	}
	for _, code := range []string{"empty", "draft", "jig_workflow", "jig_stock", "jig_overspray", "jig_calibration"} {
		if _, ok := findings[code]; !ok {
			t.Errorf("missing safety finding %q", code)
		}
	}
	if findings["empty"].Severity != "error" || findings["draft"].Severity != "warning" {
		t.Fatal("empty export or unverified hardware is not flagged")
	}
	if _, ok := findings["no_registration"]; ok {
		t.Fatal("jig workflow was treated as an unregistered sheet")
	}
}
