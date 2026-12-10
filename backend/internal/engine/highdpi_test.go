package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func TestValidateRasterDPIAndRoundedLimit(t *testing.T) {
	p := projectCopies(1)
	for dpi := MinDPI; dpi <= MaxDPI; dpi++ {
		p.DPI = dpi
		if err := ValidateRaster(p); err != nil {
			t.Fatalf("A4 at %d DPI refused: %v", dpi, err)
		}
	}
	if pixels(210000, 1200) != 9921 || pixels(297000, 1200) != 14031 {
		t.Fatal("A4 1200 DPI dimensions changed")
	}
	maxInt := int(^uint(0) >> 1)
	for _, tc := range []struct {
		name      string
		dpi, w, h int
		want      string
	}{
		{"minimum", 72, 210000, 297000, ""},
		{"physical maximum", 72, 500000, 100000, ""},
		{"below DPI", 71, 210000, 297000, "DPI must"},
		{"above DPI", 1201, 210000, 297000, "DPI must"},
		{"negative DPI", -1, 210000, 297000, "DPI must"},
		{"DPI before dimensions", maxInt, maxInt, maxInt, "DPI must"},
		{"zero width", 300, 0, 297000, "page dimensions"},
		{"negative height", 300, 210000, -1, "page dimensions"},
		{"oversize width", 72, 500001, 297000, "page dimensions"},
		{"oversize height", 72, 210000, 500001, "page dimensions"},
		{"overflowing dimensions", 1200, maxInt, maxInt, "page dimensions"},
		{"zero rounded edge", 72, 1, 297000, "zero pixels"},
		// These heights lie on either side of the rounding transition to 12501 px.
		// The accepted page has an unrounded area above 150 MP but exactly 150 MP on disk.
		{"rounded cap accepted", 1200, 254000, 264593, ""},
		{"rounded cap rejected", 1200, 254000, 264594, "150 megapixel"},
		{"both edges oversized", 1200, 500000, 500000, "150 megapixel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := projectCopies(1)
			p.DPI, p.Profile.PageWidth, p.Profile.PageHeight = tc.dpi, tc.w, tc.h
			p.Cards[0].Front.Artwork = "art"
			assets := map[string]model.Asset{"art": {Width: 630, Height: 880}}
			err := ValidateRaster(p)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
			var rasterFindings []model.Finding
			for _, f := range Preflight(p, assets) {
				if f.Code == "dpi" || f.Code == "canvas_limit" {
					rasterFindings = append(rasterFindings, f)
				}
			}
			if err == nil {
				if len(rasterFindings) != 0 {
					t.Fatalf("preflight refused valid raster: %+v", rasterFindings)
				}
			} else {
				if len(rasterFindings) != 1 || rasterFindings[0].Severity != "error" || rasterFindings[0].Message != err.Error() {
					t.Fatalf("preflight disagrees with raster validation: %+v, %v", rasterFindings, err)
				}
				if err := Render(context.Background(), p, assets, "", filepath.Join(t.TempDir(), "rejected.zip"), nil); err == nil {
					t.Fatal("render accepted invalid raster")
				}
			}
		})
	}
	if pixels(254000, 1200) != 12000 || pixels(264593, 1200) != 12500 || pixels(264594, 1200) != 12501 {
		t.Fatal("rounded cap fixture does not straddle the actual pixel boundary")
	}
}

func TestDPILeavesPhysicalGeometryUnchanged(t *testing.T) {
	p := projectCopies(10)
	baseline, err := Layout(p)
	if err != nil {
		t.Fatal(err)
	}
	cut := cutSVG(p, baseline.Sheets[0])
	for _, dpi := range []int{72, 450, 900, 1200} {
		p.DPI = dpi
		layout, err := Layout(p)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(layout, baseline) || cutSVG(p, layout.Sheets[0]) != cut {
			t.Fatalf("%d DPI changed physical placements or cut paths", dpi)
		}
	}
}

func TestCustomAndHighDPIBundle(t *testing.T) {
	dir := t.TempDir()
	im := image.NewNRGBA(image.Rect(0, 0, 4, 6))
	for y := range 6 {
		for x := range 4 {
			im.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: uint8(x * 85)})
		}
	}
	a := storeTestImage(t, dir, im)
	assets := map[string]model.Asset{a.ID: a}
	for _, dpi := range []int{450, 900, 1200} {
		t.Run(fmt.Sprint(dpi), func(t *testing.T) {
			p := projectCopies(1)
			p.DPI = dpi
			p.Profile.PageWidth, p.Profile.PageHeight = 10000, 15000
			p.Profile.Margin, p.Profile.Gap = 1000, 0
			p.Profile.Exclusions = nil
			p.Geometry = model.Geometry{Width: 4000, Height: 6000, Bleed: 1000}
			p.Cards[0].Front.Artwork = a.ID
			p.Cards[0].Front.WhiteMode = "alpha"
			p.Cards[0].Front.VarnishMode, p.Cards[0].Front.Varnish = "imported", a.ID
			out := filepath.Join(dir, fmt.Sprintf("%d.zip", dpi))
			if err := Render(context.Background(), p, assets, dir, out, nil); err != nil {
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
			w, h := pixels(10000, dpi), pixels(15000, dpi)
			front := map[string]image.Image{}
			for _, side := range []string{"front", "back"} {
				for _, layer := range []string{"color", "white", "varnish"} {
					data := entries["sheet-001/"+side+"-"+layer+".png"]
					decoded, err := png.Decode(bytes.NewReader(data))
					if err != nil {
						t.Fatal(err)
					}
					if decoded.Bounds() != image.Rect(0, 0, w, h) {
						t.Fatalf("%s %s silently changed dimensions: %v", side, layer, decoded.Bounds())
					}
					ppm := uint32((dpi*10000 + 127) / 254)
					if string(data[37:41]) != "pHYs" || binary.BigEndian.Uint32(data[41:45]) != ppm || binary.BigEndian.Uint32(data[45:49]) != ppm || data[49] != 1 {
						t.Fatalf("%s %s has incorrect %d DPI metadata", side, layer, dpi)
					}
					if side == "front" {
						front[layer] = decoded
					}
				}
			}
			for y := range h {
				for x := range w {
					alpha := color.NRGBAModel.Convert(front["color"].At(x, y)).(color.NRGBA).A
					white := color.GrayModel.Convert(front["white"].At(x, y)).(color.Gray).Y
					varnish := color.GrayModel.Convert(front["varnish"].At(x, y)).(color.Gray).Y
					if white != alpha || varnish != alpha {
						t.Fatalf("%d DPI masks misaligned at %d,%d: color alpha=%d white=%d varnish=%d", dpi, x, y, alpha, white, varnish)
					}
				}
			}
			var manifest struct {
				Snapshot model.Project `json:"snapshot"`
				Width    int           `json:"pixel_width"`
				Height   int           `json:"pixel_height"`
			}
			if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
				t.Fatal(err)
			}
			if manifest.Snapshot.DPI != dpi || manifest.Width != w || manifest.Height != h {
				t.Fatalf("manifest lost exact DPI/grid: %+v", manifest)
			}
			layout, err := Layout(p)
			if err != nil {
				t.Fatal(err)
			}
			p.DPI = 300
			if string(entries["sheet-001/cut.svg"]) != cutSVG(p, layout.Sheets[0]) || !bytes.Contains(entries["sheet-001/proof.pdf"], []byte("/MediaBox [0 0 28.346457 42.519685]")) {
				t.Fatal("DPI changed physical SVG or PDF dimensions")
			}
			if !bytes.Contains(entries["README.txt"], []byte("72 through 1200")) || !bytes.Contains(entries["README.txt"], []byte("150 megapixels")) || bytes.Contains(entries["README.txt"], []byte("1200 DPI is refused")) {
				t.Fatal("bundle contains stale DPI instructions")
			}
		})
	}
}

func TestHighDPISourceAspectRemainsBounded(t *testing.T) {
	dir := t.TempDir()
	a := storeTestImage(t, dir, image.NewNRGBA(image.Rect(0, 0, 1, 2000)))
	p := projectCopies(1)
	p.DPI = 1200
	p.Geometry = model.Geometry{Width: 4000, Height: 6000}
	s := model.DefaultSide()
	s.Artwork = a.ID
	err := paint(context.Background(), image.NewNRGBA(image.Rect(0, 0, 200, 300)), p, model.Rect{Width: 4000, Height: 6000}, s, "color", dir, map[string]model.Asset{a.ID: a})
	if err == nil || !strings.Contains(err.Error(), "resampled source exceeds 50 megapixels") {
		t.Fatalf("high-aspect source bypassed resample bound: %v", err)
	}
}
