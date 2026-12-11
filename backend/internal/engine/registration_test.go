package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
	"github.com/heph2/lorebound-print-studio/backend/internal/registration"
)

func referenceProject(n int) model.Project {
	p := projectCopies(n)
	ref, _ := registration.Lookup(registration.ReferenceID)
	p.Profile.Registration = ref.ID
	p.Profile.PageWidth, p.Profile.PageHeight = ref.PageWidth, ref.PageHeight
	return p
}

func TestRegistrationValidation(t *testing.T) {
	for _, change := range []func(*model.Project){
		func(p *model.Project) { p.Profile.Registration = "unknown" },
		func(p *model.Project) { p.Profile.PageWidth-- },
		func(p *model.Project) { p.Profile.PageHeight++ },
	} {
		p := referenceProject(1)
		change(&p)
		if ValidateRaster(p) == nil {
			t.Fatal("invalid reference accepted by raster validation")
		}
		if _, err := Layout(p); err == nil {
			t.Fatal("invalid reference accepted by layout")
		}
	}
}

func TestRegistrationLayoutReservesFrontPatchesAndBleed(t *testing.T) {
	p := referenceProject(23)
	ref, _ := registration.Lookup(p.Profile.Registration)
	layout, err := Layout(p)
	if err != nil {
		t.Fatal(err)
	}
	if layout.Capacity != 6 || len(layout.Sheets) != 4 || layout.Reason == "" {
		t.Fatalf("unexpected capacity/pagination: %+v", layout)
	}
	count, backOverlap := 0, false
	for _, sheet := range layout.Sheets {
		for _, v := range sheet.Placements {
			count++
			if !allowedRegistration(outer(v.Front, p.Geometry.Bleed), ref) {
				t.Fatal("front bleed overlaps patch")
			}
			if !allowedRegistration(outer(v.Back, p.Geometry.Bleed), ref) {
				backOverlap = true
			}
		}
	}
	if count != 23 || !backOverlap {
		t.Fatal("quantity lost or patches incorrectly excluded from backs")
	}
	p.FrontOffset = model.Point{X: 16179, Y: 9903}
	p.Cards[0].Quantity = 1
	plain := p
	plain.Profile.Registration = ""
	without, err := Layout(plain)
	if err != nil {
		t.Fatal(err)
	}
	candidate := without.Sheets[0].Placements[0]
	if candidate.Slot != 0 || !allowedRegistration(candidate.Front, ref) || allowedRegistration(outer(candidate.Front, p.Geometry.Bleed), ref) {
		t.Fatal("test must collide with bleed only")
	}
	with, err := Layout(p)
	if err != nil {
		t.Fatal(err)
	}
	if with.Sheets[0].Placements[0].Slot == 0 {
		t.Fatal("bleed-only collision accepted")
	}
	p.Profile.Exclusions = []model.Rect{with.Sheets[0].Placements[0].Back}
	custom, err := Layout(p)
	if err == nil && custom.Capacity >= with.Capacity {
		t.Fatal("custom back exclusion ignored")
	}
}

func TestRegistrationFrontOnlyFixedEdges(t *testing.T) {
	for _, dpi := range []int{72, 300, 450, 600, 900, 1200} {
		p := referenceProject(1)
		p.DPI = dpi
		patches, err := registrationPatches(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		p.FrontOffset = model.Point{X: 1234, Y: -4321}
		p.BackOffset = model.Point{X: -999, Y: 888}
		shifted, err := registrationPatches(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(patches, shifted) {
			t.Fatal("artwork offsets moved reference")
		}
		ref, _ := registration.Lookup(p.Profile.Registration)
		for i, patch := range patches {
			r := pixelRect(ref.Marks[i].Rect, dpi)
			if patch.rect != r || patch.image.Bounds().Size() != r.Size() {
				t.Fatal("patch edge rounding differs")
			}
			// Use a patch-local canvas with nonzero origin to exercise exact edges
			// at high DPI without allocating six full-page canvases.
			bounds := r.Inset(-1)
			for _, side := range []string{"front", "back"} {
				c := image.NewNRGBA(bounds)
				w, v := image.NewGray(bounds), image.NewGray(bounds)
				draw.Draw(v, bounds, image.NewUniform(color.Gray{Y: 83}), image.Point{}, draw.Src)
				paintRegistration(c, []registrationPatch{patch}, side, "color")
				paintRegistration(w, []registrationPatch{patch}, side, "white")
				paintRegistration(v, []registrationPatch{patch}, side, "varnish")
				for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
					for x := bounds.Min.X; x < bounds.Max.X; x++ {
						inside := side == "front" && image.Pt(x, y).In(r)
						wantWhite, wantVarnish := uint8(0), uint8(83)
						if inside {
							wantWhite, wantVarnish = 255, 0
						}
						if w.GrayAt(x, y).Y != wantWhite || v.GrayAt(x, y).Y != wantVarnish {
							t.Fatalf("DPI %d: ink coverage mismatch at %d,%d", dpi, x, y)
						}
						if inside {
							want := color.NRGBAModel.Convert(patch.image.At(x-r.Min.X, y-r.Min.Y)).(color.NRGBA)
							if got := c.NRGBAAt(x, y); got != want || got.A != 255 {
								t.Fatal("source RGB patch changed or nonopaque")
							}
						} else if c.NRGBAAt(x, y).A != 0 {
							t.Fatal("color escaped front patch")
						}
					}
				}
			}
		}
	}
}

func TestRegistrationBundleProvenance(t *testing.T) {
	dir := t.TempDir()
	a := storeTestImage(t, dir, image.NewNRGBA(image.Rect(0, 0, 63, 88)))
	p := referenceProject(7)
	p.DPI = 72
	p.Cards[0].Front.Artwork = a.ID
	out := filepath.Join(dir, "reference.zip")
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
		Draft     bool                 `json:"draft"`
		Snapshot  model.Project        `json:"snapshot"`
		Reference registration.Profile `json:"registration_reference"`
		Hashes    map[string]string    `json:"sha256"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	ref, _ := registration.Lookup(registration.ReferenceID)
	if !manifest.Draft || !reflect.DeepEqual(manifest.Reference, ref) || manifest.Snapshot.Profile.Registration != ref.ID {
		t.Fatal("missing draft reference snapshot")
	}
	sum := sha256.Sum256(entries["registration/reference.pdf"])
	if hex.EncodeToString(sum[:]) != ref.SourceSHA256 {
		t.Fatal("original reference PDF differs")
	}
	metadata, err := registration.Metadata(ref.ID)
	if err != nil || !bytes.Equal(entries["registration/profile.json"], metadata) {
		t.Fatal("extraction metadata lost")
	}
	for name, want := range manifest.Hashes {
		sum := sha256.Sum256(entries[name])
		if hex.EncodeToString(sum[:]) != want {
			t.Fatal("manifest hash mismatch", name)
		}
	}
	for _, sheet := range []string{"sheet-001/", "sheet-002/"} {
		for _, side := range []string{"front", "back"} {
			for _, layer := range []string{"color", "white", "varnish"} {
				im, err := png.Decode(bytes.NewReader(entries[sheet+side+"-"+layer+".png"]))
				if err != nil {
					t.Fatal(err)
				}
				r := pixelRect(ref.Marks[0].Rect, p.DPI)
				c := color.NRGBAModel.Convert(im.At(r.Min.X, r.Min.Y)).(color.NRGBA)
				if side == "front" && layer == "white" && c.R != 255 {
					t.Fatal("front underbase missing")
				}
				if side == "front" && layer == "color" && c.A != 255 {
					t.Fatal("front color missing")
				}
				if side == "back" && layer == "color" && c.A != 0 {
					t.Fatal("back marks present")
				}
				if layer == "varnish" && c.R != 0 {
					t.Fatal("varnish over marks")
				}
			}
		}
	}
	codes := map[string]bool{}
	for _, f := range Preflight(p, map[string]model.Asset{a.ID: a}) {
		codes[f.Code] = true
	}
	if codes["no_registration"] || !codes["registration_hardware"] || !codes["registration_exclusions"] {
		t.Fatal("missing uncertainty warnings")
	}
}
