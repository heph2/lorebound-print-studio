package engine

import (
	"fmt"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
	"github.com/heph2/lorebound-print-studio/backend/internal/registration"
	"math"
)

const (
	MinDPI                = 72
	MaxDPI                = 1200
	MaxCanvasPixels int64 = 150_000_000
)

// ValidateRaster bounds allocation using the same rounded edges as rendering.
// Check DPI and physical dimensions before converting either dimension to pixels.
func ValidateRaster(p model.Project) error {
	if p.Profile.Jig != "" {
		if err := validateLayout(p); err != nil {
			return err
		}
		if _, err := validateJigLayout(p); err != nil {
			return err
		}
	}
	if err := validateRegistration(p.Profile); err != nil {
		return err
	}
	if p.DPI < MinDPI || p.DPI > MaxDPI {
		return fmt.Errorf("DPI must be an integer from %d to %d", MinDPI, MaxDPI)
	}
	if p.Profile.PageWidth <= 0 || p.Profile.PageHeight <= 0 || p.Profile.PageWidth > 500000 || p.Profile.PageHeight > 500000 {
		return fmt.Errorf("page dimensions must be positive and at most 500000 micrometres")
	}
	w, h := int64(pixels(p.Profile.PageWidth, p.DPI)), int64(pixels(p.Profile.PageHeight, p.DPI))
	if w <= 0 || h <= 0 {
		return fmt.Errorf("page dimensions round to zero pixels at %d DPI", p.DPI)
	}
	if w > MaxCanvasPixels/h {
		return fmt.Errorf("page raster %dx%d exceeds the %d megapixel canvas limit; lower DPI or page dimensions", w, h, MaxCanvasPixels/1_000_000)
	}
	return nil
}

func pixels(um, dpi int) int {
	n := int64(um) * int64(dpi)
	if n < 0 {
		return int((n - 12700) / 25400)
	}
	return int((n + 12700) / 25400)
}
func intersects(a, b model.Rect) bool {
	return a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height
}
func outer(r model.Rect, b int) model.Rect {
	return model.Rect{X: r.X - b, Y: r.Y - b, Width: r.Width + 2*b, Height: r.Height + 2*b}
}
func allowed(r model.Rect, p model.Profile) bool {
	if r.X < p.Margin || r.Y < p.Margin || r.X+r.Width > p.PageWidth-p.Margin || r.Y+r.Height > p.PageHeight-p.Margin {
		return false
	}
	for _, e := range p.Exclusions {
		if intersects(r, e) {
			return false
		}
	}
	return true
}

func validateRegistration(p model.Profile) error {
	if p.Registration == "" {
		return nil
	}
	ref, ok := registration.Lookup(p.Registration)
	if !ok {
		return fmt.Errorf("unknown registration reference %q", p.Registration)
	}
	if p.PageWidth != ref.PageWidth || p.PageHeight != ref.PageHeight {
		return fmt.Errorf("registration reference requires immutable page dimensions %dx%d micrometres", ref.PageWidth, ref.PageHeight)
	}
	return nil
}

func allowedRegistration(r model.Rect, ref registration.Profile) bool {
	for _, mark := range ref.Marks {
		if intersects(r, mark.Rect) {
			return false
		}
	}
	return true
}

// validateLayout shares geometry and quantity rules between sheet and jig layouts.
func validateLayout(p model.Project) error {
	if p.Profile.Jig != "" && p.Profile.Registration != "" {
		return fmt.Errorf("jig pre-cut mode cannot include registration marks")
	}
	if err := validateRegistration(p.Profile); err != nil {
		return err
	}
	g, pr := p.Geometry, p.Profile
	if g.Width <= 0 || g.Height <= 0 || g.Width > 1000000 || g.Height > 1000000 || g.Bleed < 0 || g.Bleed > 50000 || g.Radius < 0 || g.Radius > min(g.Width, g.Height)/2 || g.Safe < 0 || g.Safe > min(g.Width, g.Height)/2 {
		return fmt.Errorf("invalid card geometry")
	}
	if pr.PageWidth <= 0 || pr.PageHeight <= 0 || pr.PageWidth > 1000000 || pr.PageHeight > 1000000 || pr.Margin < 0 || pr.Gap < 0 || pr.Margin*2 >= min(pr.PageWidth, pr.PageHeight) {
		return fmt.Errorf("invalid page profile")
	}
	if p.Flip != "long" && p.Flip != "short" {
		return fmt.Errorf("flip must be long or short")
	}
	for _, e := range pr.Exclusions {
		if e.Width <= 0 || e.Height <= 0 || e.X < 0 || e.Y < 0 || e.X+e.Width > pr.PageWidth || e.Y+e.Height > pr.PageHeight {
			return fmt.Errorf("invalid exclusion rectangle")
		}
	}
	total := 0
	ids := map[string]bool{}
	for _, c := range p.Cards {
		if c.ID == "" || ids[c.ID] {
			return fmt.Errorf("card IDs must be nonempty and unique")
		}
		ids[c.ID] = true
		if c.Quantity < 1 || c.Quantity > 10000 {
			return fmt.Errorf("quantity must be 1..10000")
		}
		total += c.Quantity
		if total > 10000 {
			return fmt.Errorf("project exceeds 10000 copies")
		}
	}
	return nil
}

// Layout keeps cut dimensions canonical. Slots reserve independent bleed on all sides.
func Layout(p model.Project) (model.LayoutResult, error) {
	r := model.LayoutResult{Sheets: []model.Sheet{}}
	if err := validateLayout(p); err != nil {
		return r, err
	}
	if p.Profile.Jig != "" {
		return layoutJig(p)
	}
	ref, _ := registration.Lookup(p.Profile.Registration)
	g, pr := p.Geometry, p.Profile
	sw, sh := g.Width+2*g.Bleed, g.Height+2*g.Bleed
	r.Columns = (pr.PageWidth - 2*pr.Margin + pr.Gap) / (sw + pr.Gap)
	r.Rows = (pr.PageHeight - 2*pr.Margin + pr.Gap) / (sh + pr.Gap)
	if r.Columns*r.Rows > 10000 {
		return r, fmt.Errorf("too many slots")
	}
	slots := []model.Placement{}
	for y := range r.Rows {
		for x := range r.Columns {
			f := model.Rect{X: pr.Margin + g.Bleed + x*(sw+pr.Gap), Y: pr.Margin + g.Bleed + y*(sh+pr.Gap), Width: g.Width, Height: g.Height}
			b := f
			if p.Flip == "long" {
				b.X = pr.PageWidth - f.X - f.Width
			} else {
				b.Y = pr.PageHeight - f.Y - f.Height
			}
			f.X += p.FrontOffset.X
			f.Y += p.FrontOffset.Y
			b.X += p.BackOffset.X
			b.Y += p.BackOffset.Y
			if allowed(outer(f, g.Bleed), pr) && allowed(outer(b, g.Bleed), pr) && allowedRegistration(outer(f, g.Bleed), ref) {
				slots = append(slots, model.Placement{Slot: y*r.Columns + x, Front: f, Back: b})
			}
		}
	}
	r.Capacity = len(slots)
	if r.Capacity == 0 {
		return r, fmt.Errorf("no full-size card slots fit the page, exclusions and offsets")
	}
	if r.Capacity < 9 {
		r.Reason = "Fewer than nine slots fit the full-size cards, bleed, margins, exclusions and duplex offsets."
	}
	n := 0
	for _, c := range p.Cards {
		for copy := range c.Quantity {
			if n%r.Capacity == 0 {
				r.Sheets = append(r.Sheets, model.Sheet{Index: len(r.Sheets) + 1, Placements: []model.Placement{}})
			}
			v := slots[n%r.Capacity]
			v.CardID = c.ID
			v.Copy = copy + 1
			i := len(r.Sheets) - 1
			r.Sheets[i].Placements = append(r.Sheets[i].Placements, v)
			n++
		}
	}
	return r, nil
}

func resolvedBack(p model.Project, c model.Card) model.Side {
	s := c.Back
	if s.Artwork == "" {
		s.Artwork = p.DefaultBack
	}
	return s
}
func mode(s string, def string) string {
	if s == "" {
		return def
	}
	return s
}
func Preflight(p model.Project, assets map[string]model.Asset) []model.Finding {
	f := []model.Finding{}
	add := func(code, severity, msg, id, field string) {
		f = append(f, model.Finding{Code: code, Severity: severity, Message: msg, CardID: id, Field: field})
	}
	if _, err := Layout(p); err != nil {
		add("geometry", "error", err.Error(), "", "geometry")
	}
	if err := ValidateRaster(p); err != nil {
		code, field := "canvas_limit", "profile"
		if p.DPI < MinDPI || p.DPI > MaxDPI {
			code, field = "dpi", "dpi"
		}
		add(code, "error", err.Error(), "", field)
	}
	if p.Profile.Jig != "" {
		add("draft", "warning", "Draft only: jig fit, printing, curing and individual-card front/back alignment are not physically verified.", "", "profile")
		add("jig_workflow", "warning", "Pre-cut blank cards on the separate A4 9-up sheets, then load up to five pockets per print batch. Follow loading.csv; flip each card individually into the same pocket for its back, never flip the whole jig.", "", "profile.jig")
		add("jig_stock", "warning", "The nominal 0.7 mm recess is deeper than the nominal 0.375 mm stock. Measure the actual stock, recess, 5 mm insert and complete loaded assembly; confirm head clearance and suitability before printing.", "", "profile.jig")
		add("jig_overspray", "warning", "Bleed prints beyond pre-cut cards and soils the jig. Digital bleed footprints are checked, but physical overspray clearance is unverified; validate all channels on sacrificial stock.", "", "geometry.bleed")
		add("jig_calibration", "warning", "Load card blanks against each pocket's LEFT and BOTTOM edges, with circular finger notches at TOP. Use the complete 324 × 107.9 mm canvas for manual Studio XY calibration; its top-left artwork origin is not a verified machine origin. Confirm bed orientation, stock thickness and front/back offsets physically.", "", "profile.jig")
	} else {
		add("draft", "warning", "Draft only: hardware registration, cutting and duplex alignment are not physically verified.", "", "profile")
	}
	if p.Profile.Jig == "" && p.Profile.Registration == "" {
		add("no_registration", "warning", "No printer/cutter registration marks are included.", "", "profile.registration")
	} else if ref, ok := registration.Lookup(p.Profile.Registration); p.Profile.Jig == "" && ok {
		if !ref.HardwareVerified {
			add("registration_hardware", "warning", "Reference patches are included, but hardware registration and cutting are not physically verified.", "", "profile.registration")
		}
		if !ref.ExclusionZonesVerified {
			add("registration_exclusions", "warning", "Silhouette Studio shaded exclusion zones are not verified or inferred; only the measured marker patches and custom exclusions are reserved.", "", "profile.registration")
		}
	}
	if len(p.Cards) == 0 {
		add("empty", "error", "Project has no cards.", "", "cards")
	}
	for _, c := range p.Cards {
		for _, entry := range []struct {
			name string
			s    model.Side
		}{{"front", c.Front}, {"back", resolvedBack(p, c)}} {
			s := entry.s
			field := entry.name
			if s.Artwork == "" {
				sev := "warning"
				if field == "front" {
					sev = "error"
				}
				add("missing_artwork", sev, "Missing "+field+" artwork; absent backs remain transparent with empty masks.", c.ID, field)
			}
			for _, id := range []string{s.Artwork, s.White, s.Varnish} {
				if id != "" {
					if _, ok := assets[id]; !ok {
						add("missing_asset", "error", "Referenced asset is unavailable: "+id, c.ID, field)
					}
				}
			}
			if v := mode(s.Fit, "fill"); v != "fill" && v != "fit" {
				add("fit", "error", "Fit must be fit or fill.", c.ID, field)
			}
			switch mode(s.BleedMode, "extend") {
			case "extend", "mirror", "source":
			case "none", "scale":
				add("bleed", "warning", "Bleed mode "+s.BleedMode+" may expose edges or crop artwork.", c.ID, field)
			default:
				add("bleed", "error", "Bleed mode must be extend, mirror, none, scale or source.", c.ID, field)
			}
			if s.BleedMode == "source" && s.SourceCrop == nil {
				add("source_crop", "error", "Source bleed requires source_crop in oriented original artwork pixels.", c.ID, field+".source_crop")
			}
			if s.SourceCrop != nil {
				if a, ok := assets[s.Artwork]; ok && !s.SourceCrop.ValidWithin(a.Width, a.Height) {
					add("source_crop", "error", "Source crop must be a positive trim region within the oriented original artwork.", c.ID, field+".source_crop")
				}
			}
			for _, m := range []struct{ v, id string }{{s.WhiteMode, s.White}, {s.VarnishMode, s.Varnish}} {
				switch mode(m.v, "empty") {
				case "empty", "full", "alpha":
				case "imported":
					if m.id == "" {
						add("mask", "error", "Imported mask requires an asset.", c.ID, field)
					}
				default:
					add("mask", "error", "Mask mode must be empty, full, alpha or imported.", c.ID, field)
				}
			}
			if artwork, ok := assets[s.Artwork]; ok {
				for _, mask := range []struct{ mode, id, field string }{{s.WhiteMode, s.White, "white"}, {s.VarnishMode, s.Varnish, "varnish"}} {
					if mask.mode != "imported" {
						continue
					}
					if a, ok := assets[mask.id]; ok && (a.Width <= 0 || a.Height <= 0 || artwork.Width <= 0 || artwork.Height <= 0 || int64(a.Width)*int64(artwork.Height) != int64(a.Height)*int64(artwork.Width)) {
						add("mask_aspect", "error", "Imported mask must have the same oriented aspect ratio as its artwork; mismatched coverage cannot be stretched.", c.ID, field+"."+mask.field)
					}
				}
			}
			if a, ok := assets[s.Artwork]; ok && s.Artwork != "" {
				width, height := a.Width, a.Height
				if s.SourceCrop != nil && s.SourceCrop.ValidWithin(width, height) {
					width, height = s.SourceCrop.Width, s.SourceCrop.Height
				}
				effective := math.Min(float64(width)*25400/float64(p.Geometry.Width), float64(height)*25400/float64(p.Geometry.Height))
				if width < pixels(p.Geometry.Width, p.DPI) || height < pixels(p.Geometry.Height, p.DPI) {
					add("resolution", "warning", fmt.Sprintf("Source resolution %.0f DPI is below export DPI.", effective), c.ID, field)
				}
			}
		}
	}
	return f
}
