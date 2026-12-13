package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/heph2/lorebound-print-studio/backend/internal/jig"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
	"github.com/heph2/lorebound-print-studio/backend/internal/registration"
)

type contextWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w contextWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.w.Write(b)
}

type bundle struct {
	ctx    context.Context
	z      *zip.Writer
	hashes map[string]string
}

func (b *bundle) add(name string, encode func(io.Writer) error) error {
	if err := b.ctx.Err(); err != nil {
		return err
	}
	h := &zip.FileHeader{Name: name, Method: zip.Store}
	h.SetMode(0644)
	out, err := b.z.CreateHeader(h)
	if err != nil {
		return err
	}
	sum := sha256.New()
	if err = encode(contextWriter{b.ctx, io.MultiWriter(out, sum)}); err != nil {
		return err
	}
	b.hashes[name] = hex.EncodeToString(sum.Sum(nil))
	return nil
}
func (b *bundle) bytes(name string, data []byte) error {
	return b.add(name, func(w io.Writer) error { _, err := w.Write(data); return err })
}

// Render writes one immutable snapshot. The final path is published only after closing the ZIP.
func Render(ctx context.Context, p model.Project, assets map[string]model.Asset, assetDir, outputPath string, progress func(float64, string)) (err error) {
	findings := Preflight(p, assets)
	for _, f := range findings {
		if f.Severity == "error" {
			return fmt.Errorf("%s: %s", f.Code, f.Message)
		}
	}
	layout, err := Layout(p)
	if err != nil {
		return err
	}
	var jigReference *jig.Profile
	if p.Profile.Jig != "" {
		ref, ok := jig.Lookup(p.Profile.Jig)
		if !ok {
			return fmt.Errorf("unknown jig profile %q", p.Profile.Jig)
		}
		jigReference = &ref
	}
	patches, err := registrationPatches(ctx, p)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(outputPath), ".draft-*.zip")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { tmp.Close(); os.Remove(name) }()
	z := zip.NewWriter(tmp)
	b := bundle{ctx: ctx, z: z, hashes: map[string]string{}}
	cards := map[string]model.Card{}
	for _, c := range p.Cards {
		cards[c.ID] = c
	}
	bounds := image.Rect(0, 0, pixels(p.Profile.PageWidth, p.DPI), pixels(p.Profile.PageHeight, p.DPI))
	completed := 0
	for _, sheet := range layout.Sheets {
		prefix := fmt.Sprintf("sheet-%03d/", sheet.Index)
		if jigReference != nil {
			prefix = fmt.Sprintf("batch-%03d/", sheet.Index)
		}
		proofs := [][]byte{}
		for _, side := range []string{"front", "back"} {
			for _, layer := range []string{"color", "white", "varnish"} {
				if err = ctx.Err(); err != nil {
					return err
				}
				var canvas draw.Image
				if layer == "color" {
					canvas = image.NewNRGBA(bounds)
				} else {
					canvas = image.NewGray(bounds)
				}
				for _, placement := range sheet.Placements {
					if err = ctx.Err(); err != nil {
						return err
					}
					c := cards[placement.CardID]
					s, r := c.Front, placement.Front
					if side == "back" {
						s = resolvedBack(p, c)
						r = placement.Back
					}
					if err = paint(ctx, canvas, p, r, s, layer, assetDir, assets); err != nil {
						return fmt.Errorf("%s %s %s: %w", c.Name, side, layer, err)
					}
				}
				paintRegistration(canvas, patches, side, layer)
				var raster image.Image = canvas
				if coverage, ok := canvas.(*image.Gray); ok {
					// Alpha pixels represent white with this opacity. Reuse the
					// coverage buffer instead of allocating a full RGBA canvas.
					raster = &image.Alpha{Pix: coverage.Pix, Stride: coverage.Stride, Rect: coverage.Rect}
				}
				if err = b.add(prefix+side+"-"+layer+".png", func(w io.Writer) error { return png.Encode(&densityWriter{w: w, dpi: p.DPI}, raster) }); err != nil {
					return err
				}
				if layer == "color" {
					jpg := proofJPEG(canvas)
					proofs = append(proofs, jpg)
					if side == "front" {
						if err = b.bytes(prefix+"preview.jpg", jpg); err != nil {
							return err
						}
					}
				}
				completed++
				if progress != nil {
					unit := "Sheet"
					if jigReference != nil {
						unit = "Batch"
					}
					progress(float64(completed)/float64(len(layout.Sheets)*6+1), fmt.Sprintf("%s %d: %s %s", unit, sheet.Index, side, layer))
				}
			}
		}
		if jigReference == nil {
			if err = b.bytes(prefix+"cut.svg", []byte(cutSVG(p, sheet))); err != nil {
				return err
			}
		}
		if err = b.bytes(prefix+"proof.pdf", proofPDF(p, proofs)); err != nil {
			return err
		}
		if err = b.bytes(prefix+"calibration-front.svg", []byte(calibrationSVG(p, sheet, false))); err != nil {
			return err
		}
		if err = b.bytes(prefix+"calibration-back.svg", []byte(calibrationSVG(p, sheet, true))); err != nil {
			return err
		}
	}
	readme := "LOREBOUND PRINT STUDIO — DRAFT EXPORT\n\nHardware unverified. Print proof.pdf at actual size, never fit-to-page. Calibration targets are generic asymmetric measurement aids, NOT machine registration marks and NOT cut files.\n\nEach sheet contains six aligned full-page PNG layers. Color uses straight RGBA transparency. White and varnish PNGs contain WHITE pixels with coverage encoded ONLY in alpha: transparent=0/no ink, opaque white=255/full ink, partial opacity=partial coverage. There is NO opaque black background. Imported mask grayscale is multiplied by its own alpha; inversion occurs before alpha multiplication. Missing backs leave all three channels transparent. All sides share one canonical geometry and absolute rounded pixel edges. Long flip reflects slot X; short flip reflects slot Y; artwork is never mirrored or rotated. Offsets affect each corresponding side's artwork, not fixed registration patches. Cut paths stay in front coordinates.\n\nArtwork sources are EXIF-oriented and ICC-normalized to sRGB using libvips, then Lanczos3 resampled. Imported masks use the artwork's normalized fit/fill transform (normalized full-image coordinates). Extend clamps at trim edges; mirror reflects at trim edges; none clips at trim; scale fits/fills the bleed rectangle and can crop artwork. Source bleed fits source_crop (oriented original artwork pixels) to trim and preserves available surrounding source pixels without synthesizing missing bleed. The full original image is retained; all channels share its transform. Rounded bleed is clipped independently from the canonical cut.\n\nInteger DPI from 72 through 1200 is supported, at most 150 megapixels per page using actual rounded pixel dimensions; page dimensions must be positive and at most 500 mm per edge. Source and resampled images are limited to 50 megapixels; one canvas and one artwork source per step. Previews/proofs are reduced resolution and use the exact rendered color canvas. SVG cut files contain only closed paths, no marks. All measured physical alignment and software import scale remain operator checks.\n"
	if jigReference != nil {
		if err = exportJig(&b, p, layout, *jigReference, cards); err != nil {
			return err
		}
		readme = jigReadme
	}
	var registrationReference *registration.Profile
	if ref, ok := registration.Lookup(p.Profile.Registration); ok {
		registrationReference = &ref
		readme += "\nREGISTRATION REFERENCE (DRAFT)\nThe original raster RGB patches are included at fixed FRONT page positions, independently of artwork offsets, with an opaque white underbase across each full patch and zero varnish. Patches use Catmull-Rom quality resampling at export DPI, not vector reconstruction. No marks are placed on backs. Only patch rectangles and your custom exclusions are reserved; Silhouette Studio shaded exclusion zones are NOT verified or inferred. Hardware registration and cutting remain unverified. Keep the immutable reference page size and print at actual size. The registration/ directory includes original source PDF, exact extraction metadata and lossless source patches.\n"
		metadata, e := registration.Metadata(ref.ID)
		if e != nil {
			return e
		}
		if err = b.bytes("registration/profile.json", metadata); err != nil {
			return err
		}
		files := []string{"reference.pdf"}
		for _, mark := range ref.Marks {
			files = append(files, mark.File)
		}
		for _, file := range files {
			data, e := registration.ReadFile(ref.ID, file)
			if e != nil {
				return e
			}
			if err = b.bytes("registration/"+file, data); err != nil {
				return err
			}
		}
	} else {
		readme += "\nNo printer/cutter registration marks are included.\n"
	}
	readme += "\nImported mask samples are coverage data, not color: EXIF orientation and Lanczos3 resampling apply, but ICC/sRGB tone conversion does not. Artwork and artwork-derived alpha use the shared sRGB normalization pipeline.\n" + `
PRINT CHANNELS ARE NOT PASS COUNTS
For each side, white is an opaque underbase, color is artwork, and varnish is the finish on the same physical sheet. Card quantity controls copies/layout, not ink passes. Configure ink density and layer/pass count in xTool Studio.
For reflective foil, do not choose a full white underbase unless you intend to cover the foil. Use selective white coverage where you need opacity and leave it at zero where the substrate reflection should remain. Varnish is independent.

xTool Studio: send the white PNG to WHITE ONLY, color PNG to COLOR ONLY and varnish PNG to VARNISH ONLY. The mask background is transparent, not an opaque rectangle. Preserve transparency on import; do not flatten it onto black or white. Studio Desktop 1.11 documents opacity-aware white/varnish output and "Print by grayscale"; enabling it is compatible with these white masks, but not a substitute for transparency. Do not select automatic White+Color on the color artwork when using an independent selective white mask.
Keep all files at the manifest's full-page physical dimensions, same XY origin and scale. Do not crop transparent margins or independently auto-fit/Smart Mask the channels. Underbase, color, then varnish is the test sequence for a top-view foil card; verify the actual process on a test piece and keep the sheet fixed between separate jobs. This application does not send an automatic multi-ink machine job. A combined White+Color mode may handle its own pass sequence, but that does not prove it uses the supplied custom white mask.
Reference: https://support.xtool.com/article/4157
Flat-print example and automatic White+Color explanation: https://support.xtool.com/article/3736

The calibration-*.svg files are measurement targets, NOT Cameo 5 registration marks. Do not substitute them for Silhouette Studio marks.
`
	if err = b.bytes("README.txt", []byte(readme)); err != nil {
		return err
	}
	manifest := struct {
		Schema       int                    `json:"schema_version"`
		Draft        bool                   `json:"draft"`
		Project      model.Project          `json:"snapshot"`
		Layout       model.LayoutResult     `json:"layout"`
		Assets       map[string]model.Asset `json:"assets"`
		PixelWidth   int                    `json:"pixel_width"`
		PixelHeight  int                    `json:"pixel_height"`
		Warnings     []model.Finding        `json:"findings"`
		Hashes       map[string]string      `json:"sha256"`
		Software     string                 `json:"software"`
		Polarity     string                 `json:"mask_polarity"`
		Registration *registration.Profile  `json:"registration_reference,omitempty"`
		Jig          *jig.Profile           `json:"jig_profile,omitempty"`
	}{
		Schema: 1, Draft: true, Project: p, Layout: layout, Assets: assets,
		PixelWidth: bounds.Dx(), PixelHeight: bounds.Dy(), Warnings: findings,
		Hashes: b.hashes, Software: "Lorebound Print Studio / govips v2.16.0 / libvips " + vips.Version,
		Polarity:     "white RGB; alpha 0=none,255=full; imported grayscale multiplied by source alpha",
		Registration: registrationReference, Jig: jigReference,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err = b.bytes("manifest.json", data); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(name, outputPath); err != nil {
		return err
	}
	if progress != nil {
		progress(1, "Draft export complete")
	}
	return nil
}
func proofJPEG(src image.Image) []byte {
	w := min(1200, src.Bounds().Dx())
	h := src.Bounds().Dy() * w / src.Bounds().Dx()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := sample(src, x*src.Bounds().Dx()/w, y*src.Bounds().Dy()/h, "none")
			a := uint32(c.A)
			out.SetRGBA(x, y, color.RGBA{R: uint8((uint32(c.R)*a + 255*(255-a) + 127) / 255), G: uint8((uint32(c.G)*a + 255*(255-a) + 127) / 255), B: uint8((uint32(c.B)*a + 255*(255-a) + 127) / 255), A: 255})
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, out, &jpeg.Options{Quality: 88})
	return b.Bytes()
}
func svgHead(p model.Project) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%.3fmm" height="%.3fmm" viewBox="0 0 %.3f %.3f">`, float64(p.Profile.PageWidth)/1000, float64(p.Profile.PageHeight)/1000, float64(p.Profile.PageWidth)/1000, float64(p.Profile.PageHeight)/1000)
}
func cutSVG(p model.Project, s model.Sheet) string {
	var b strings.Builder
	b.WriteString(svgHead(p))
	for _, v := range s.Placements {
		r := v.Front
		x, y, w, h, rad := float64(r.X)/1000, float64(r.Y)/1000, float64(r.Width)/1000, float64(r.Height)/1000, float64(p.Geometry.Radius)/1000
		if rad == 0 {
			fmt.Fprintf(&b, `<path fill="none" stroke="black" stroke-width="0.1" d="M %.3f %.3f h %.3f v %.3f h %.3f Z"/>`, x, y, w, h, -w)
		} else {
			fmt.Fprintf(&b, `<path fill="none" stroke="black" stroke-width="0.1" d="M %.3f %.3f H %.3f`, x+rad, y, x+w-rad)
			fmt.Fprintf(&b, ` A %.3f %.3f 0 0 1 %.3f %.3f V %.3f`, rad, rad, x+w, y+rad, y+h-rad)
			fmt.Fprintf(&b, ` A %.3f %.3f 0 0 1 %.3f %.3f H %.3f`, rad, rad, x+w-rad, y+h, x+rad)
			fmt.Fprintf(&b, ` A %.3f %.3f 0 0 1 %.3f %.3f V %.3f`, rad, rad, x, y+h-rad, y+rad)
			fmt.Fprintf(&b, ` A %.3f %.3f 0 0 1 %.3f %.3f Z"/>`, rad, rad, x+rad, y)
		}
	}
	b.WriteString("</svg>")
	return b.String()
}
func calibrationSVG(p model.Project, s model.Sheet, back bool) string {
	var b strings.Builder
	b.WriteString(svgHead(p))
	b.WriteString(`<g fill="none" stroke="black" stroke-width="0.2">`)
	for i, v := range s.Placements {
		r := v.Front
		if back {
			r = v.Back
		}
		x, y := float64(r.X)/1000, float64(r.Y)/1000
		fmt.Fprintf(&b, `<path d="M %.3f %.3f h 12 l -3 -2 m 3 2 l -3 2 M %.3f %.3f h 6 m -3 -3 v 6"/><rect x="%.3f" y="%.3f" width="10" height="10"/><text x="%.3f" y="%.3f" fill="black" stroke="none" font-size="3">%d %s TOP</text>`, x+5, y+5, x+5, y+15, x+5, y+22, x+5, y+38, i+1, map[bool]string{false: "FRONT", true: "BACK"}[back])
	}
	b.WriteString("</g></svg>")
	return b.String()
}

// A self-contained PDF with physical MediaBox; JPEG proof pages contain the actual composed artwork.
func proofPDF(p model.Project, jpgs [][]byte) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	obj := func(n int, data []byte) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n", n)
		b.Write(data)
		b.WriteString("\nendobj\n")
	}
	obj(1, []byte("<< /Type /Catalog /Pages 2 0 R >>"))
	obj(2, []byte("<< /Type /Pages /Kids [3 0 R 6 0 R] /Count 2 >>"))
	w, h := float64(p.Profile.PageWidth)*72/25400, float64(p.Profile.PageHeight)*72/25400
	for i, jpg := range jpgs {
		n := 3 + i*3
		conf, _, _ := image.DecodeConfig(bytes.NewReader(jpg))
		obj(n, []byte(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.6f %.6f] /Resources << /XObject << /Im %d 0 R >> >> /Contents %d 0 R >>", w, h, n+1, n+2)))
		data := []byte(fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n", conf.Width, conf.Height, len(jpg)))
		data = append(data, jpg...)
		data = append(data, []byte("\nendstream")...)
		obj(n+1, data)
		commands := fmt.Sprintf("q %.6f 0 0 %.6f 0 0 cm /Im Do Q\n", w, h)
		obj(n+2, []byte(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(commands), commands)))
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, off := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), start)
	return b.Bytes()
}
