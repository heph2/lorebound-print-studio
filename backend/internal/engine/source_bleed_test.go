package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func TestSourceBleedPreservesNativePixelsAndCoverage(t *testing.T) {
	dir := t.TempDir()
	im := image.NewNRGBA(image.Rect(0, 0, 40, 60))
	mask := image.NewNRGBA(im.Bounds())
	for y := range 60 {
		for x := range 40 {
			alpha := uint8(80 + x*3)
			im.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 5), G: uint8(y * 3), B: 123, A: alpha})
			mask.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: alpha})
		}
	}
	a, m := storeTestImage(t, dir, im), storeTestImage(t, dir, mask)
	assets := map[string]model.Asset{a.ID: a, m.ID: m}
	p := projectCopies(1)
	p.DPI = 254 // Exactly 100 micrometres per pixel: the trim maps 1:1.
	p.Geometry = model.Geometry{Width: 2000, Height: 3000, Bleed: 1200}
	r := model.Rect{X: 3000, Y: 3000, Width: 2000, Height: 3000}
	s := model.DefaultSide()
	s.Artwork, s.BleedMode = a.ID, "source"
	s.SourceCrop = &model.SourceCrop{X: 7, Y: 11, Width: 20, Height: 30}
	s.WhiteMode, s.VarnishMode, s.Varnish = "alpha", "imported", m.ID
	bounds := image.Rect(0, 0, 80, 90)
	art, white, varnish := image.NewNRGBA(bounds), image.NewGray(bounds), image.NewGray(bounds)
	for _, v := range []struct {
		dst   draw.Image
		layer string
	}{{art, "color"}, {white, "white"}, {varnish, "varnish"}} {
		if err := paint(context.Background(), v.dst, p, r, s, v.layer, dir, assets); err != nil {
			t.Fatal(err)
		}
	}
	area := pixelRect(outer(r, p.Geometry.Bleed), p.DPI)
	for y := range bounds.Dy() {
		for x := range bounds.Dx() {
			want := color.NRGBA{}
			ux, uy := (float64(x)+0.5)*100, (float64(y)+0.5)*100
			if image.Pt(x, y).In(area) && roundedContains(ux, uy, outer(r, p.Geometry.Bleed), float64(p.Geometry.Bleed)) {
				// An asymmetric crop gives source origin (23,19), not the
				// origin of a resized full frame fitted to the trim rectangle.
				want = im.NRGBAAt(x-23, y-19)
			}
			got := art.NRGBAAt(x, y)
			if got != want || white.GrayAt(x, y).Y != want.A || varnish.GrayAt(x, y).Y != want.A {
				t.Fatalf("pixel %d,%d: color=%v white=%d varnish=%d, want=%v", x, y, got, white.GrayAt(x, y).Y, varnish.GrayAt(x, y).Y, want)
			}
		}
	}
	if art.NRGBAAt(27, 45).A == 0 || art.NRGBAAt(20, 45).A != 0 {
		t.Fatal("native bleed was removed or extended beyond the source")
	}
	// Repeat with actual resampling: coverage RGB must not be premultiplied
	// into alpha, and color/alpha/imported masks must stay registered.
	p.DPI = 508
	hiBounds := image.Rect(0, 0, 160, 180)
	hiArt, hiWhite, hiVarnish := image.NewNRGBA(hiBounds), image.NewGray(hiBounds), image.NewGray(hiBounds)
	for _, v := range []struct {
		dst   draw.Image
		layer string
	}{{hiArt, "color"}, {hiWhite, "white"}, {hiVarnish, "varnish"}} {
		if err := paint(context.Background(), v.dst, p, r, s, v.layer, dir, assets); err != nil {
			t.Fatal(err)
		}
	}
	for y := range hiBounds.Dy() {
		for x := range hiBounds.Dx() {
			alpha := hiArt.NRGBAAt(x, y).A
			if hiWhite.GrayAt(x, y).Y != alpha || hiVarnish.GrayAt(x, y).Y != alpha {
				t.Fatalf("resampled source coverage misaligned at %d,%d", x, y)
			}
		}
	}
	p.DPI = 254
	// Full and inverted masks must not fabricate coverage where native bleed is absent.
	for _, mode := range []string{"full", "alpha", "imported", "empty"} {
		s.WhiteMode, s.White, s.WhiteInvert = mode, m.ID, true
		out := image.NewGray(bounds)
		if err := paint(context.Background(), out, p, r, s, "white", dir, assets); err != nil {
			t.Fatal(err)
		}
		if out.GrayAt(20, 45).Y != 0 {
			t.Fatalf("%s inverted coverage synthesized missing source bleed", mode)
		}
		if mode == "imported" && out.GrayAt(35, 45).Y != 0 {
			t.Fatal("imported inversion did not precede alpha multiplication")
		}
	}
	// Painting at the edge of a canvas clips without moving the source transform.
	clipped := image.NewNRGBA(image.Rect(25, 25, 45, 55))
	if err := paint(context.Background(), clipped, p, r, s, "color", dir, assets); err != nil {
		t.Fatal(err)
	}
	if clipped.NRGBAAt(35, 45) != art.NRGBAAt(35, 45) {
		t.Fatal("canvas clipping moved the source transform")
	}
}

func TestSourceBleedProportionalMaskAndWiderTrim(t *testing.T) {
	dir := t.TempDir()
	im := image.NewNRGBA(image.Rect(0, 0, 80, 100))
	mask := image.NewGray(image.Rect(0, 0, 160, 200))
	for y := range 100 {
		for x := range 80 {
			v := uint8(0)
			if x >= 40 {
				v = 255
			}
			im.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
			for yy := range 2 {
				for xx := range 2 {
					mask.SetGray(x*2+xx, y*2+yy, color.Gray{Y: v})
				}
			}
		}
	}
	a, m := storeTestImage(t, dir, im), storeTestImage(t, dir, mask)
	assets := map[string]model.Asset{a.ID: a, m.ID: m}
	p := projectCopies(1)
	p.DPI = 254
	p.Geometry = model.Geometry{Width: 6000, Height: 8800, Bleed: 500}
	r := model.Rect{X: 1000, Y: 1000, Width: 6000, Height: 8800}
	s := model.DefaultSide()
	s.Artwork, s.BleedMode = a.ID, "source"
	// A 63.5:88 trim is deliberately wider than the physical cut. Height sets
	// fill scale; the trim is centered and never distorted to 60:88.
	s.SourceCrop = &model.SourceCrop{X: 8, Y: 6, Width: 64, Height: 88}
	s.WhiteMode, s.White = "imported", m.ID
	art, coverage := image.NewNRGBA(image.Rect(0, 0, 90, 110)), image.NewGray(image.Rect(0, 0, 90, 110))
	if err := paint(context.Background(), art, p, r, s, "color", dir, assets); err != nil {
		t.Fatal(err)
	}
	if err := paint(context.Background(), coverage, p, r, s, "white", dir, assets); err != nil {
		t.Fatal(err)
	}
	for _, x := range []int{20, 55} {
		want := uint8(0)
		if x == 55 {
			want = 255
		}
		if art.NRGBAAt(x, 50).R != want || coverage.GrayAt(x, 50).Y != want {
			t.Fatal("proportional mask transform shifted", x)
		}
	}
	// Trim center is x=40; source x=40 must map to it (origin=0).
	if art.NRGBAAt(39, 50).R != 0 || art.NRGBAAt(40, 50).R != 255 {
		t.Fatal("wider trim was stretched or incorrectly centered")
	}
}

func TestSourceCropPreflightAndActualDimensions(t *testing.T) {
	dir := t.TempDir()
	a := storeTestImage(t, dir, image.NewNRGBA(image.Rect(0, 0, 40, 60)))
	p := projectCopies(1)
	p.DPI = 300
	p.Geometry = model.Geometry{Width: 2000, Height: 3000}
	p.Cards[0].Front.Artwork, p.Cards[0].Front.BleedMode = a.ID, "source"
	for _, crop := range []*model.SourceCrop{nil, {X: -1, Width: 20, Height: 30}, {Width: 0, Height: 30}, {X: 30, Width: 20, Height: 30}} {
		p.Cards[0].Front.SourceCrop = crop
		found := false
		for _, f := range Preflight(p, map[string]model.Asset{a.ID: a}) {
			if f.Code == "source_crop" && f.Severity == "error" {
				found = true
			}
		}
		if !found {
			t.Fatalf("invalid crop accepted by preflight: %+v", crop)
		}
		// Stale/raw-orientation metadata must never let an invalid actual crop through paint.
		metadata := a
		metadata.Width, metadata.Height = 100, 100
		if err := paint(context.Background(), image.NewNRGBA(image.Rect(0, 0, 100, 100)), p, model.Rect{Width: 2000, Height: 3000}, p.Cards[0].Front, "color", dir, map[string]model.Asset{a.ID: metadata}); err == nil {
			t.Fatalf("invalid actual crop painted: %+v", crop)
		}
	}
	p.Cards[0].Front.SourceCrop = &model.SourceCrop{X: 7, Y: 11, Width: 20, Height: 30}
	resolution := false
	for _, f := range Preflight(p, map[string]model.Asset{a.ID: a}) {
		if f.Code == "source_crop" || f.Code == "bleed" && f.Severity == "error" {
			t.Fatalf("valid source bleed refused: %+v", f)
		}
		if f.Code == "resolution" {
			resolution = true
		}
	}
	if !resolution {
		t.Fatal("resolution used full-image dimensions instead of trim pixels")
	}
	// Match the export grid: rounding 88 mm at 1200 DPI gives 4157 pixels,
	// not a fractional-height requirement that warns about its own native grid.
	p.DPI = 1200
	p.Geometry = model.Geometry{Width: 63000, Height: 88000}
	a.Width, a.Height = 3047, 4205
	for _, sample := range []struct {
		height int
		warn   bool
	}{{4157, false}, {4156, true}} {
		p.Cards[0].Front.SourceCrop = &model.SourceCrop{X: 24, Y: 24, Width: 3000, Height: sample.height}
		resolution = false
		for _, f := range Preflight(p, map[string]model.Asset{a.ID: a}) {
			resolution = resolution || f.Code == "resolution"
		}
		if resolution != sample.warn {
			t.Fatalf("native-grid resolution warning for height %d: got %v, want %v", sample.height, resolution, sample.warn)
		}
	}
}

func TestFullImageSourceCropMatchesLegacyTransform(t *testing.T) {
	dir := t.TempDir()
	im := image.NewNRGBA(image.Rect(0, 0, 13, 19))
	for y := range 19 {
		for x := range 13 {
			im.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 17), G: uint8(y * 11), B: 80, A: uint8(50 + x*15)})
		}
	}
	a := storeTestImage(t, dir, im)
	p := projectCopies(1)
	p.DPI = 300
	p.Geometry = model.Geometry{Width: 2000, Height: 3000, Bleed: 500}
	r := model.Rect{X: 1000, Y: 1000, Width: 2000, Height: 3000}
	for _, fit := range []string{"fit", "fill"} {
		for _, bleed := range []string{"extend", "mirror", "none", "scale"} {
			s := model.DefaultSide()
			s.Artwork, s.Fit, s.BleedMode = a.ID, fit, bleed
			legacy, crop := image.NewNRGBA(image.Rect(0, 0, 60, 70)), image.NewNRGBA(image.Rect(0, 0, 60, 70))
			assets := map[string]model.Asset{a.ID: a}
			if err := paint(context.Background(), legacy, p, r, s, "color", dir, assets); err != nil {
				t.Fatal(err)
			}
			s.SourceCrop = &model.SourceCrop{Width: 13, Height: 19}
			if err := paint(context.Background(), crop, p, r, s, "color", dir, assets); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(legacy.Pix, crop.Pix) {
				t.Fatalf("full-image crop changed legacy %s/%s transform", fit, bleed)
			}
		}
	}
}

func TestJigSourceBleedBundlePreservesCropAndPrecut(t *testing.T) {
	dir := t.TempDir()
	im := image.NewNRGBA(image.Rect(0, 0, 67, 92))
	draw.Draw(im, im.Bounds(), image.NewUniform(color.NRGBA{R: 200, A: 255}), image.Point{}, draw.Src)
	a := storeTestImage(t, dir, im)
	p := jigProject(1)
	p.DPI, p.Geometry.Bleed = 72, 500
	s := &p.Cards[0].Front
	s.Artwork, s.BleedMode, s.WhiteMode = a.ID, "source", "alpha"
	s.SourceCrop = &model.SourceCrop{X: 2, Y: 2, Width: 63, Height: 88}
	out := filepath.Join(dir, "source-jig.zip")
	if err := Render(context.Background(), p, map[string]model.Asset{a.ID: a}, dir, out, nil); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	entries := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries[f.Name] = data
	}
	var manifest struct {
		Snapshot model.Project `json:"snapshot"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(manifest.Snapshot.Cards[0].Front.SourceCrop, s.SourceCrop) || manifest.Snapshot.Geometry.Bleed != 500 {
		t.Fatal("snapshot lost native crop or bleed")
	}
	assertJigCutGeometry(t, entries["precut/sheet-001.svg"], 1, 3)
	zero := p
	zero.Geometry.Bleed = 0
	before, err := Layout(zero)
	if err != nil {
		t.Fatal(err)
	}
	after, err := Layout(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) || cutSVG(zero, before.CutSheets[0]) != cutSVG(p, after.CutSheets[0]) {
		t.Fatal("overspray changed precut geometry or pocket placement")
	}
	plan := cutPlanProject(1)
	plan.Geometry.Bleed = 500
	if _, err := BuildCutPlan(plan, 1, cutPlanDevice(), cutPlanSettings()); err != nil {
		t.Fatal("bounded overspray blocked independent precut", err)
	}
}

func TestJigBleedFootprintsBoundsOverlapAndExclusions(t *testing.T) {
	for _, bleed := range []int{0, 1, 500, 775} {
		p := jigProject(1)
		p.Geometry.Bleed = bleed
		if _, err := Layout(p); err != nil {
			t.Fatalf("bounded %d bleed refused: %v", bleed, err)
		}
		if err := ValidateRaster(p); err != nil {
			t.Fatalf("bounded %d bleed cannot be saved: %v", bleed, err)
		}
	}
	for _, tc := range []struct {
		name, want string
		change     func(*model.Project)
	}{
		{"overlap", "overlap", func(p *model.Project) { p.Geometry.Bleed = 776 }},
		{"canvas", "canvas", func(p *model.Project) { p.Geometry.Bleed = 1251 }},
		{"front exclusion", "front", func(p *model.Project) {
			p.Geometry.Bleed = 500
			p.FrontOffset.X = 300
			p.Profile.Exclusions = []model.Rect{{X: 64900, Y: 50000, Width: 1, Height: 1}}
		}},
		{"back exclusion", "back", func(p *model.Project) {
			p.Geometry.Bleed = 500
			p.BackOffset.X = 300
			p.Profile.Exclusions = []model.Rect{{X: 64900, Y: 50000, Width: 1, Height: 1}}
		}},
		{"unused pocket exclusion", "slot 5", func(p *model.Project) {
			p.Geometry.Bleed = 500
			p.Profile.Exclusions = []model.Rect{{X: 259000, Y: 50000, Width: 1, Height: 1}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := jigProject(1)
			tc.change(&p)
			if _, err := Layout(p); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s rejection: %v", tc.want, err)
			}
			if err := ValidateRaster(p); err == nil {
				t.Fatal("unsafe footprint accepted at save")
			}
		})
	}
}
