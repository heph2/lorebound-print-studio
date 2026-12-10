package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func TestMain(m *testing.M) { vips.Startup(nil); code := m.Run(); vips.Shutdown(); os.Exit(code) }
func projectCopies(n int) model.Project {
	p := model.DefaultProject()
	p.DPI = 300
	p.Cards = []model.Card{{ID: "card", Name: "Asymmetric", Quantity: n, Front: model.DefaultSide(), Back: model.DefaultSide()}}
	return p
}
func TestPaginationAndBleedBounds(t *testing.T) {
	for _, n := range []int{1, 9, 10, 23} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			p := projectCopies(n)
			l, err := Layout(p)
			if err != nil {
				t.Fatal(err)
			}
			if l.Capacity != 9 || len(l.Sheets) != (n+8)/9 {
				t.Fatalf("unexpected pagination: %+v", l)
			}
			again, _ := Layout(p)
			if !reflect.DeepEqual(l, again) {
				t.Fatal("nondeterministic")
			}
			count := 0
			for _, s := range l.Sheets {
				for i, v := range s.Placements {
					count++
					if v.Copy != count {
						t.Fatal("copy order")
					}
					for _, r := range []model.Rect{v.Front, v.Back} {
						if !allowed(outer(r, p.Geometry.Bleed), p.Profile) {
							t.Fatal("clipped bleed")
						}
					}
					for _, other := range s.Placements[:i] {
						if intersects(outer(v.Front, p.Geometry.Bleed), outer(other.Front, p.Geometry.Bleed)) || intersects(outer(v.Back, p.Geometry.Bleed), outer(other.Back, p.Geometry.Bleed)) {
							t.Fatal("overlapping bleed")
						}
					}
				}
			}
			if count != n {
				t.Fatal("lost quantity")
			}
		})
	}
}
func TestDuplexOffsetsExclusions(t *testing.T) {
	for _, flip := range []string{"long", "short"} {
		p := projectCopies(23)
		p.Flip = flip
		p.FrontOffset = model.Point{X: 50, Y: 50}
		p.BackOffset = model.Point{X: -50, Y: -50}
		p.Profile.Exclusions = []model.Rect{{X: 5000, Y: 5000, Width: 10000, Height: 10000}}
		l, err := Layout(p)
		if err != nil {
			t.Fatal(err)
		}
		if l.Capacity >= 9 {
			t.Fatal("exclusion ignored")
		}
		for _, s := range l.Sheets {
			for _, v := range s.Placements {
				fx, fy := v.Front.X-p.FrontOffset.X, v.Front.Y-p.FrontOffset.Y
				bx, by := v.Back.X-p.BackOffset.X, v.Back.Y-p.BackOffset.Y
				if flip == "long" {
					if bx != p.Profile.PageWidth-fx-v.Front.Width || by != fy {
						t.Fatal("long transform")
					}
				} else {
					if bx != fx || by != p.Profile.PageHeight-fy-v.Front.Height {
						t.Fatal("short transform")
					}
				}
				if !allowed(outer(v.Front, p.Geometry.Bleed), p.Profile) || !allowed(outer(v.Back, p.Geometry.Bleed), p.Profile) {
					t.Fatal("excluded placement")
				}
			}
		}
	}
	p := projectCopies(1)
	p.Profile.PageWidth = 60000
	if _, err := Layout(p); err == nil {
		t.Fatal("impossible layout accepted")
	}
}
func TestPixelEdges(t *testing.T) {
	for _, dpi := range []int{72, 300, 450, 600, 900, 1200} {
		if dpi == 600 && (pixels(210000, dpi) != 4961 || pixels(297000, dpi) != 7016) {
			t.Fatal("A4 dimensions")
		}
		a := model.Rect{X: 5000, Y: 5000, Width: 65000, Height: 90000}
		b := a
		b.X += a.Width
		if pixelRect(a, dpi).Max.X != pixelRect(b, dpi).Min.X {
			t.Fatal("shared boundary differs")
		}
	}
	if pixels(12700, 73) != 37 || pixels(-12700, 73) != -37 {
		t.Fatal("half-pixel edges must round away from zero")
	}
}
func storeTestImage(t *testing.T, dir string, im image.Image) model.Asset {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b.Bytes())
	id := hex.EncodeToString(h[:])
	if err := os.WriteFile(filepath.Join(dir, id), b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return model.Asset{ID: id, Hash: id, Width: im.Bounds().Dx(), Height: im.Bounds().Dy(), Mime: "image/png"}
}
func TestMasksShareTransformAndPreserveAlpha(t *testing.T) {
	dir := t.TempDir()
	im := image.NewNRGBA(image.Rect(0, 0, 20, 30))
	for y := range 30 {
		for x := range 20 {
			im.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: uint8(x * 255 / 19)})
		}
	}
	a := storeTestImage(t, dir, im)
	assets := map[string]model.Asset{a.ID: a}
	p := projectCopies(1)
	p.Geometry = model.Geometry{Width: 20000, Height: 30000, Bleed: 1000, Radius: 0}
	p.DPI = 300
	r := model.Rect{X: 2000, Y: 2000, Width: 20000, Height: 30000}
	bounds := image.Rect(0, 0, 400, 500)
	s := model.DefaultSide()
	s.Artwork = a.ID
	s.WhiteMode = "alpha"
	s.VarnishMode = "imported"
	s.Varnish = a.ID
	art := image.NewNRGBA(bounds)
	alpha := image.NewGray(bounds)
	mask := image.NewGray(bounds)
	for _, v := range []struct {
		dst interface {
			Set(int, int, color.Color)
			ColorModel() color.Model
			Bounds() image.Rectangle
			At(int, int) color.Color
		}
		layer string
	}{{art, "color"}, {alpha, "white"}, {mask, "varnish"}} {
		if err := paint(context.Background(), v.dst, p, r, s, v.layer, dir, assets); err != nil {
			t.Fatal(err)
		}
	}
	for y := range bounds.Dy() {
		for x := range bounds.Dx() {
			av := art.NRGBAAt(x, y).A
			if alpha.GrayAt(x, y).Y != av {
				t.Fatalf("alpha misalignment at %d,%d", x, y)
			}
			if mask.GrayAt(x, y).Y != av {
				t.Fatalf("import mask alpha differs at %d,%d", x, y)
			}
		}
	}
	s.VarnishInvert = true
	inv := image.NewGray(bounds)
	if err := paint(context.Background(), inv, p, r, s, "varnish", dir, assets); err != nil {
		t.Fatal(err)
	}
	for _, v := range inv.Pix {
		if v != 0 {
			t.Fatal("inverted white imported coverage must stay zero, including transparent pixels")
		}
	}
}
func TestDraftBundle(t *testing.T) {
	dir := t.TempDir()
	im := image.NewNRGBA(image.Rect(0, 0, 63, 88))
	for y := range 88 {
		for x := range 63 {
			im.SetNRGBA(x, y, color.NRGBA{R: 240, G: uint8(y * 2), B: uint8(x * 3), A: 255})
		}
	}
	a := storeTestImage(t, dir, im)
	p := projectCopies(1)
	p.Cards[0].Front.Artwork = a.ID
	p.Cards[0].Front.WhiteMode = "alpha"
	out := filepath.Join(dir, "draft.zip")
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
		r, _ := f.Open()
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		entries[f.Name] = data
	}
	for _, side := range []string{"front", "back"} {
		for _, layer := range []string{"color", "white", "varnish"} {
			name := "sheet-001/" + side + "-" + layer + ".png"
			data := entries[name]
			cfg, err := png.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Width != 2480 || cfg.Height != 3508 {
				t.Fatalf("wrong A4 pixels %dx%d", cfg.Width, cfg.Height)
			}
			if string(data[37:41]) != "pHYs" || binary.BigEndian.Uint32(data[41:45]) != 11811 {
				t.Fatal("missing physical DPI metadata")
			}
			if side == "back" {
				decoded, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				c := color.NRGBAModel.Convert(decoded.At(300, 300)).(color.NRGBA)
				if layer == "color" && c.A != 0 {
					t.Fatal("missing back must be transparent")
				}
				if layer != "color" && c.R != 0 {
					t.Fatal("missing back mask must be zero")
				}
			}
		}
	}
	cut := string(entries["sheet-001/cut.svg"])
	if !strings.Contains(cut, `width="210.000mm"`) || !strings.Contains(cut, " Z") || strings.Contains(cut, "<rect") || strings.Contains(cut, "<text") {
		t.Fatal("invalid cut-only physical SVG")
	}
	if !bytes.Contains(entries["sheet-001/proof.pdf"], []byte("/MediaBox [0 0 595.275591 841.889764]")) {
		t.Fatal("proof not physical A4")
	}
	var manifest struct {
		Hashes map[string]string `json:"sha256"`
		Draft  bool              `json:"draft"`
	}
	if err = json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if !manifest.Draft {
		t.Fatal("not marked draft")
	}
	for name, want := range manifest.Hashes {
		sum := sha256.Sum256(entries[name])
		if hex.EncodeToString(sum[:]) != want {
			t.Fatal("manifest hash mismatch", name)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := filepath.Join(dir, "cancelled.zip")
	if err = Render(ctx, p, map[string]model.Asset{a.ID: a}, dir, cancelled, nil); err == nil {
		t.Fatal("cancelled render succeeded")
	}
	if _, err = os.Stat(cancelled); !os.IsNotExist(err) {
		t.Fatal("partial output published")
	}
}

func TestEmptyMaskDoesNotLoadArtwork(t *testing.T) {
	p := projectCopies(1)
	s := model.DefaultSide()
	s.Artwork = "not-a-loadable-asset"
	if err := paint(context.Background(), image.NewGray(image.Rect(0, 0, 10, 10)), p, model.Rect{}, s, "white", t.TempDir(), nil); err != nil {
		t.Fatalf("empty coverage loaded artwork: %v", err)
	}
	if err := paint(context.Background(), image.NewGray(image.Rect(0, 0, 10, 10)), p, model.Rect{}, s, "varnish", t.TempDir(), nil); err != nil {
		t.Fatalf("empty coverage loaded artwork: %v", err)
	}
}

func TestImportedMaskAspectPreflight(t *testing.T) {
	p := projectCopies(1)
	p.Cards[0].Front.Artwork = "art"
	p.Cards[0].Front.WhiteMode = "imported"
	p.Cards[0].Front.White = "mask"
	assets := map[string]model.Asset{"art": {Width: 630, Height: 880}, "mask": {Width: 1260, Height: 1760}}
	aspectErrors := func() int {
		n := 0
		for _, f := range Preflight(p, assets) {
			if f.Code == "mask_aspect" && f.Severity == "error" {
				n++
			}
		}
		return n
	}
	if aspectErrors() != 0 {
		t.Fatal("matching proportional mask refused")
	}
	assets["mask"] = model.Asset{Width: 880, Height: 630}
	if aspectErrors() != 1 {
		t.Fatal("mismatched mask not rejected")
	}
	p.Cards[0].Front.WhiteMode = "empty"
	if aspectErrors() != 0 {
		t.Fatal("inactive mask should not block export")
	}
}
