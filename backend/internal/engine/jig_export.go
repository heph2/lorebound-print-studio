package engine

import (
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/heph2/lorebound-print-studio/backend/internal/jig"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

// Only the separate A4 stock layout is a cutter input. Print batches retain the
// full carrier canvas and use the same raster renderer as ordinary sheets.
func exportJig(b *bundle, p model.Project, layout model.LayoutResult, ref jig.Profile, cards map[string]model.Card) error {
	cutProject := p
	cutProject.Profile = model.Profile{PageWidth: 210000, PageHeight: 297000}
	for _, sheet := range layout.CutSheets {
		if err := b.bytes(fmt.Sprintf("precut/sheet-%03d.svg", sheet.Index), []byte(cutSVG(cutProject, sheet))); err != nil {
			return err
		}
		if err := b.bytes(fmt.Sprintf("precut/sheet-%03d.dxf", sheet.Index), []byte(precutDXF(cutProject, sheet))); err != nil {
			return err
		}
	}
	if err := b.add("loading.csv", func(w io.Writer) error {
		csvWriter := csv.NewWriter(w)
		if err := csvWriter.Write([]string{"batch", "slot", "card_id", "card_name", "copy", "cut_sheet", "cut_slot", "x_mm", "y_mm", "width_mm", "height_mm", "back_x_mm", "back_y_mm"}); err != nil {
			return err
		}
		for _, sheet := range layout.Sheets {
			for _, placement := range sheet.Placements {
				r := placement.Front
				if err := csvWriter.Write([]string{
					strconv.Itoa(sheet.Index), strconv.Itoa(placement.Slot), placement.CardID,
					cards[placement.CardID].Name, strconv.Itoa(placement.Copy),
					strconv.Itoa(placement.CutSheet), strconv.Itoa(placement.CutSlot),
					millimetres(r.X), millimetres(r.Y), millimetres(r.Width), millimetres(r.Height),
					millimetres(placement.Back.X), millimetres(placement.Back.Y),
				}); err != nil {
					return err
				}
			}
		}
		csvWriter.Flush()
		return csvWriter.Error()
	}); err != nil {
		return err
	}
	metadata, err := json.MarshalIndent(ref, "", "  ")
	if err != nil {
		return err
	}
	if err := b.bytes("jig/profile.json", metadata); err != nil {
		return err
	}
	return b.bytes("jig/placement-guide.svg", []byte(jigPlacementGuide(ref)))
}

func millimetres(um int) string {
	return strconv.FormatFloat(float64(um)/1000, 'f', 3, 64)
}

// This deliberately contains labels and rectangles: it is an operator diagram,
// never a print layer or a cutter file. Datums come only from the fixed catalog.
func jigPlacementGuide(ref jig.Profile) string {
	var b strings.Builder
	b.WriteString(svgHead(model.Project{Profile: model.Profile{PageWidth: ref.PageWidth, PageHeight: ref.PageHeight}}))
	b.WriteString(`<title>`)
	_ = xml.EscapeText(&b, []byte(ref.Name))
	b.WriteString(` — placement guide, NOT FOR PRINT OR CUT</title><g font-family="sans-serif" font-size="3"><text x="3" y="4">TOP — circular finger-notch side; NOT FOR PRINT OR CUT</text><text x="3" y="9">Load each card against LEFT and BOTTOM. CSV slots are zero-based. Flip cards individually, same pocket.</text>`)
	for i, pocket := range ref.Pockets {
		x, y := millimetres(pocket.X), millimetres(pocket.Y)
		w, h := millimetres(pocket.Width), millimetres(pocket.Height)
		cardY := pocket.Y + pocket.Height - ref.CardHeight
		fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" fill="none" stroke="#555" stroke-width="0.2"/>`, x, y, w, h)
		fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" fill="none" stroke="#16834a" stroke-width="0.15" stroke-dasharray="1 1"/>`, x, millimetres(cardY), millimetres(ref.CardWidth), millimetres(ref.CardHeight))
		fmt.Fprintf(&b, `<path d="M %s %s V %s H %s" fill="none" stroke="#16834a" stroke-width="0.5"/><text x="%s" y="%s">Pocket %d / CSV slot %d</text><text x="%s" y="%s">63 x 88 mm — TOP</text>`, x, millimetres(cardY), millimetres(pocket.Y+pocket.Height), millimetres(pocket.X+ref.CardWidth), millimetres(pocket.X+3000), millimetres(cardY+9000), i+1, i, millimetres(pocket.X+3000), millimetres(cardY+15000))
	}
	b.WriteString(`<text x="3" y="106">Insert top-left XY is a layout datum, NOT a calibrated machine origin. Hardware unverified.</text></g></svg>`)
	return b.String()
}

const jigReadme = `LOREBOUND PRINT STUDIO — PRE-CUT JIG DRAFT EXPORT

HARDWARE UNVERIFIED. This ZIP is PNG/SVG interchange, NOT a native xTool .xs job. No job is generated for or sent automatically to a printer or cutter. Physical fit, machine origin, ink adhesion, curing and registration accuracy require operator tests.

1. PRE-CUT BLANK STOCK IN SILHOUETTE STUDIO
Import ONE of precut/sheet-NNN.dxf (Basic Edition) or sheet-NNN.svg (Designer Edition or higher), never both: they describe the SAME cuts. DXF coordinates are millimetres; confirm that one card measures 63 x 88 mm and the complete 9-up grid 195 x 270 mm after import. Set A4 210 x 297 mm at actual size, with no automatic fit or registration marks. The centered 3 x 3 grid uses 63 x 88 mm rounded blanks, 3 mm gaps and only the actual requested copies on the final sheet. These paths cut empty stock, independently of artwork and print offsets. No page outline, labels, calibration or registration marks are cut. Keep the blanks identified by cut_sheet (one-based) and cut_slot (zero-based, row-major 0..8).

2. LOAD THE FUSION JIG OMNI MINI CARRIER
Use loading.csv for each batch. batch and copy are one-based; slot is the zero-based physical pocket 0..4, and matches the guide's CSV slot labels. Names may contain commas, quotes and newlines: open as CSV, not by splitting lines. Every row identifies its source blank by cut_sheet/cut_slot. Load each card against its pocket's LEFT and BOTTOM datum, TOP toward the circular finger notches. Leave unused pockets empty. jig/profile.json and manifest.json carry canonical dimensions and the hardware source SHA-256; jig/placement-guide.svg is an operator diagram, NEVER a print layer or cutter input.

The nominal pocket recess is 0.700 mm and stock is 0.375 mm thick: stock may sit 0.325 mm below the insert surface. Verify head clearance, usable focus/print height, card flatness and physical fit with your actual carrier, stock and any support. The 5 mm insert thickness and catalog dimensions are not a guarantee of machine clearance. Do not infer the printer working area or machine origin from the carrier frame.

3. MANUALLY IMPORT THE SIX PRINT CHANNELS IN XTOOL STUDIO
Each batch-NNN/ contains front/back color, white and varnish PNGs, all on the same full 324 x 107.9 mm canvas at the selected DPI with physical density metadata. Color is straight RGBA. White and varnish are WHITE on TRANSPARENT: alpha=0 means no ink, alpha=255 full coverage, partial alpha intermediate coverage. No opaque black background is exported. Empty backs and unused pockets are transparent in all channels. In xTool Studio assign white to WHITE ONLY, artwork to COLOR ONLY, varnish to VARNISH ONLY; preserve PNG transparency without flattening. Studio 1.11 supports opacity-aware masks; Print by grayscale is compatible with the white pixels, not required to hide an opaque black rectangle. Keep the carrier fixed and preserve all full-canvas margins, XY origin and scale across channels. Do not crop, rotate, mirror or auto-fit independent channels.

Use the complete canvas to establish XY placement and calibrate in Studio; the insert's top-left is only the app layout datum, not a calibrated machine origin. Front/back offsets are recorded in the manifest and CSV; cuts never move with these offsets. For the back, flip EACH CARD individually while preserving TOP and return it to the SAME pocket and LEFT/BOTTOM datum, rather than flipping the whole carrier or reflecting pocket positions. Finish all channels on one side before unloading or flipping. Reload the carrier/cards manually for each batch and side; inspect the loading table before every run. The app does not orchestrate passes, alignment, loading or curing.

proof.pdf and preview.jpg are reduced-resolution visual aids. calibration-front.svg and calibration-back.svg are measurement aids, NOT cutter inputs, registration marks or production print layers. Do not cut or automatically send any guide, proof or calibration file. Validate on sacrificial stock before production. Optional bleed prints beyond the pre-cut card and soils the jig. Digital bleed footprints are checked against the canvas, exclusions and other slots; physical overspray clearance remains unverified.

Artwork is EXIF-oriented and ICC-normalized to sRGB using libvips and Lanczos3 resampling. Source bleed fits source_crop, a trim region in oriented original artwork pixels, to the unchanged 63 x 88 mm cut. It uses only available surrounding original pixels and leaves missing native bleed transparent. The full original image and source_crop are retained in the snapshot. Imported masks share artwork's fit/fill and crop transform and are coverage multiplied by alpha; mask inversion happens before alpha multiplication. Card quantity controls copies, not ink pass counts. Configure and verify ink density, height, white/color/varnish channel sequencing and pass counts in Studio.
`
