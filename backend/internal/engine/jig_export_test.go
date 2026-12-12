package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/heph2/lorebound-print-studio/backend/internal/jig"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

func TestJigBundleBlankMappingAndChannels(t *testing.T) {
	dir := t.TempDir()
	art := image.NewNRGBA(image.Rect(0, 0, 63, 88))
	for y := range 88 {
		for x := range 63 {
			c := color.NRGBA{R: 255, A: 255}
			if y >= 44 {
				c = color.NRGBA{B: 255, A: 255}
			}
			art.SetNRGBA(x, y, c)
		}
	}
	a := storeTestImage(t, dir, art)
	ref, ok := jig.Lookup(jig.ID)
	if !ok {
		t.Fatal("missing canonical jig")
	}
	p := projectCopies(6)
	p.DPI = 72
	p.Profile.Jig = ref.ID
	p.Profile.PageWidth, p.Profile.PageHeight = ref.PageWidth, ref.PageHeight
	p.Profile.Margin, p.Profile.Gap = 0, 0
	p.Geometry.Bleed, p.Geometry.Radius = 0, 2500
	p.FrontOffset = model.Point{X: 100, Y: -100}
	p.BackOffset = model.Point{X: 200, Y: -200}
	p.Cards[0].Name = "Foil, \"A\"\nsecond line"
	p.Cards[0].Front.Artwork = a.ID
	p.Cards[0].Front.WhiteMode, p.Cards[0].Front.VarnishMode = "alpha", "full"
	p.Cards[0].Back = p.Cards[0].Front
	other := p.Cards[0]
	other.ID, other.Name, other.Quantity = "other", "Other", 5
	other.Back = model.DefaultSide()
	p.Cards = append(p.Cards, other)
	out := filepath.Join(dir, "jig.zip")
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
		if _, exists := entries[f.Name]; exists {
			t.Fatal("duplicate ZIP entry", f.Name)
		}
		entries[f.Name] = data
		if strings.HasPrefix(f.Name, "sheet-") || strings.HasPrefix(f.Name, "batch-") && strings.HasSuffix(f.Name, "/cut.svg") {
			t.Fatal("jig print batch exposed as sheet/cut input", f.Name)
		}
	}
	var manifest struct {
		Draft  bool               `json:"draft"`
		Layout model.LayoutResult `json:"layout"`
		Jig    jig.Profile        `json:"jig_profile"`
		Hashes map[string]string  `json:"sha256"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if !manifest.Draft || !reflect.DeepEqual(manifest.Jig, ref) || len(ref.SourceSHA256) != 64 || ref.HardwareVerified {
		t.Fatal("lost draft/catalog hardware provenance", manifest.Jig)
	}
	var profile jig.Profile
	if err := json.Unmarshal(entries["jig/profile.json"], &profile); err != nil || !reflect.DeepEqual(profile, ref) {
		t.Fatal("bundle catalog does not match manifest", err)
	}
	if len(manifest.Hashes) != len(entries)-1 {
		t.Fatal("not all payloads covered by manifest hashes")
	}
	for name, data := range entries {
		if name == "manifest.json" {
			continue
		}
		sum := sha256.Sum256(data)
		if manifest.Hashes[name] != hex.EncodeToString(sum[:]) {
			t.Fatal("payload hash mismatch", name)
		}
	}
	if len(manifest.Layout.Sheets) != 3 || len(manifest.Layout.CutSheets) != 2 {
		t.Fatal("lost partial print/cut batch", manifest.Layout)
	}
	rows, err := csv.NewReader(bytes.NewReader(entries["loading.csv"])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 12 {
		t.Fatal("loading table lost copies", len(rows))
	}
	for i, row := range rows[1:] {
		card, copy := p.Cards[0], i+1
		if i >= 6 {
			card, copy = p.Cards[1], i-5
		}
		placement := manifest.Layout.Sheets[i/5].Placements[i%5]
		pocket := ref.Pockets[i%5]
		front := model.Rect{X: pocket.X + p.FrontOffset.X, Y: pocket.Y + pocket.Height - ref.CardHeight + p.FrontOffset.Y, Width: ref.CardWidth, Height: ref.CardHeight}
		back := model.Rect{X: pocket.X + p.BackOffset.X, Y: pocket.Y + pocket.Height - ref.CardHeight + p.BackOffset.Y, Width: ref.CardWidth, Height: ref.CardHeight}
		if placement.Front != front || placement.Back != back {
			t.Fatalf("batch copy %d moved or reflected its physical pocket: front=%+v back=%+v", i, placement.Front, placement.Back)
		}
		want := []string{
			strconv.Itoa(i/5 + 1), strconv.Itoa(i % 5), card.ID, card.Name, strconv.Itoa(copy),
			strconv.Itoa(i/9 + 1), strconv.Itoa(i % 9),
			millimetres(placement.Front.X), millimetres(placement.Front.Y), "63.000", "88.000",
			millimetres(placement.Back.X), millimetres(placement.Back.Y),
		}
		if !reflect.DeepEqual(row, want) {
			t.Fatalf("copy %d CSV mismatch:\n got %q\nwant %q", i, row, want)
		}
		cut := manifest.Layout.CutSheets[i/9].Placements[i%9]
		if placement.CutSheet != i/9+1 || placement.CutSlot != i%9 || cut.CardID != card.ID || cut.Copy != copy {
			t.Fatalf("wrong blank-to-pocket mapping for copy %d: %+v / %+v", i, placement, cut)
		}
	}
	for i, count := range []int{9, 2} {
		assertJigCutGeometry(t, entries[fmt.Sprintf("precut/sheet-%03d.svg", i+1)], count, 2.5)
	}
	if _, exists := entries["precut/sheet-003.svg"]; exists {
		t.Fatal("extra stock sheet")
	}
	assertJigGuideGeometry(t, entries["jig/placement-guide.svg"], ref)
	for _, sheet := range manifest.Layout.Sheets {
		for _, side := range []string{"front", "back"} {
			channels := map[string]image.Image{}
			for _, layer := range []string{"color", "white", "varnish"} {
				name := fmt.Sprintf("batch-%03d/%s-%s.png", sheet.Index, side, layer)
				data := entries[name]
				im, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(name, err)
				}
				if im.Bounds().Dx() != pixels(324000, p.DPI) || im.Bounds().Dy() != pixels(107900, p.DPI) {
					t.Fatal("cropped or wrong-sized channel", name, im.Bounds())
				}
				if len(data) < 54 || string(data[37:41]) != "pHYs" || binary.BigEndian.Uint32(data[41:45]) != 2835 || binary.BigEndian.Uint32(data[45:49]) != 2835 || data[49] != 1 {
					t.Fatal("missing or incorrect physical density", name)
				}
				channels[layer] = im
			}
			// Check every exported pixel, including all unused pockets and margins.
			// Grayscale underbase and varnish must exactly match artwork coverage.
			for y := range channels["color"].Bounds().Dy() {
				for x := range channels["color"].Bounds().Dx() {
					want := uint8(0)
					ux, uy := (float64(x)+0.5)*25400/float64(p.DPI), (float64(y)+0.5)*25400/float64(p.DPI)
					for _, v := range sheet.Placements {
						r := v.Front
						if side == "back" {
							if v.CardID == other.ID {
								continue
							}
							r = v.Back
						}
						if roundedContains(ux, uy, r, float64(p.Geometry.Radius)) {
							want = 255
						}
					}
					c := color.NRGBAModel.Convert(channels["color"].At(x, y)).(color.NRGBA)
					w := color.GrayModel.Convert(channels["white"].At(x, y)).(color.Gray).Y
					v := color.GrayModel.Convert(channels["varnish"].At(x, y)).(color.Gray).Y
					if c.A != want || w != want || v != want {
						t.Fatalf("batch %d %s pixel %d,%d: alpha/white/varnish %d/%d/%d, want %d", sheet.Index, side, x, y, c.A, w, v, want)
					}
				}
			}
			for _, v := range sheet.Placements {
				if side == "back" && v.CardID == other.ID {
					continue
				}
				r := v.Front
				if side == "back" {
					r = v.Back
				}
				for _, fraction := range []int{1, 3} {
					x, y := pixels(r.X+r.Width/2, p.DPI), pixels(r.Y+r.Height*fraction/4, p.DPI)
					c := color.NRGBAModel.Convert(channels["color"].At(x, y)).(color.NRGBA)
					if fraction == 1 && (c.R < 250 || c.B > 5) || fraction == 3 && (c.B < 250 || c.R > 5) {
						t.Fatal("artwork rotated, mirrored vertically, or mapped to wrong pocket", sheet.Index, side, v.Slot, c)
					}
				}
			}
		}
	}
}

func assertJigCutGeometry(t *testing.T, data []byte, count int, radius float64) {
	t.Helper()
	var svg struct {
		Width   string `xml:"width,attr"`
		Height  string `xml:"height,attr"`
		ViewBox string `xml:"viewBox,attr"`
		Paths   []struct {
			D string `xml:"d,attr"`
		} `xml:"path"`
		Rects []struct{} `xml:"rect"`
		Texts []struct{} `xml:"text"`
	}
	if err := xml.Unmarshal(data, &svg); err != nil {
		t.Fatal(err)
	}
	if svg.Width != "210.000mm" || svg.Height != "297.000mm" || svg.ViewBox != "0 0 210.000 297.000" || len(svg.Paths) != count || len(svg.Rects) != 0 || len(svg.Texts) != 0 {
		t.Fatal("incorrect A4 cutter document", svg)
	}
	number := regexp.MustCompile(`-?[0-9]+(?:\.[0-9]+)?`)
	for i, path := range svg.Paths {
		var values []float64
		for _, text := range number.FindAllString(path.D, -1) {
			value, err := strconv.ParseFloat(text, 64)
			if err != nil {
				t.Fatal(err)
			}
			values = append(values, value)
		}
		x, y := 7.5+float64(i%3)*66, 13.5+float64(i/3)*91
		if len(values) != 34 {
			t.Fatal("unexpected rounded path coordinates", path.D)
		}
		for index, want := range map[int]float64{0: x + radius, 1: y, 2: x + 63 - radius, 3: radius, 4: radius, 8: x + 63, 9: y + radius, 10: y + 88 - radius, 16: x + 63 - radius, 17: y + 88, 18: x + radius, 24: x, 25: y + 88 - radius, 26: y + radius, 32: x + radius, 33: y} {
			if values[index] != want {
				t.Fatalf("cut slot %d path coordinate %d = %g, want %g", i, index, values[index], want)
			}
		}
	}
}

func assertJigGuideGeometry(t *testing.T, data []byte, ref jig.Profile) {
	t.Helper()
	var svg struct {
		Groups []struct {
			Rects []struct {
				X      float64 `xml:"x,attr"`
				Y      float64 `xml:"y,attr"`
				Width  float64 `xml:"width,attr"`
				Height float64 `xml:"height,attr"`
			} `xml:"rect"`
		} `xml:"g"`
	}
	if err := xml.Unmarshal(data, &svg); err != nil {
		t.Fatal(err)
	}
	if len(svg.Groups) != 1 || len(svg.Groups[0].Rects) != 10 {
		t.Fatal("guide does not contain five pocket/card pairs")
	}
	for i, pocket := range ref.Pockets {
		for j, expected := range []model.Rect{pocket, {X: pocket.X, Y: pocket.Y + pocket.Height - ref.CardHeight, Width: ref.CardWidth, Height: ref.CardHeight}} {
			r := svg.Groups[0].Rects[i*2+j]
			if r.X != float64(expected.X)/1000 || r.Y != float64(expected.Y)/1000 || r.Width != float64(expected.Width)/1000 || r.Height != float64(expected.Height)/1000 {
				t.Fatal("guide does not represent canonical pocket and left/bottom card datum", i, j, r)
			}
		}
	}
}
