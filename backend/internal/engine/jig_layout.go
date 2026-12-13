package engine

import (
	"fmt"

	"github.com/heph2/lorebound-print-studio/backend/internal/jig"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

// A blank is seated on the left and bottom of its pocket. Offsets calibrate
// printing only; they never move the independently cut A4 blanks.
func jigCardRect(pocket model.Rect, ref jig.Profile, offset model.Point) (model.Rect, bool) {
	r := model.Rect{X: pocket.X, Y: pocket.Y + pocket.Height - ref.CardHeight, Width: ref.CardWidth, Height: ref.CardHeight}
	// Bound offsets before adding them, including arbitrary user-supplied ints.
	if offset.X < 0 || offset.X > pocket.Width-r.Width || offset.Y < -(pocket.Height-r.Height) || offset.Y > 0 {
		return model.Rect{}, false
	}
	r.X += offset.X
	r.Y += offset.Y
	return r, r.X >= 0 && r.Y >= 0 && r.X <= ref.PageWidth-r.Width && r.Y <= ref.PageHeight-r.Height
}

func validateJigLayout(p model.Project) (jig.Profile, error) {
	ref, ok := jig.Lookup(p.Profile.Jig)
	if !ok {
		return ref, fmt.Errorf("unknown jig profile %q", p.Profile.Jig)
	}
	if p.Profile.Registration != "" {
		return ref, fmt.Errorf("jig pre-cut mode cannot include registration marks")
	}
	if p.Profile.PageWidth != ref.PageWidth || p.Profile.PageHeight != ref.PageHeight {
		return ref, fmt.Errorf("jig requires immutable canvas dimensions %dx%d micrometres", ref.PageWidth, ref.PageHeight)
	}
	if p.Geometry.Width != ref.CardWidth || p.Geometry.Height != ref.CardHeight {
		return ref, fmt.Errorf("jig requires immutable card dimensions %dx%d micrometres", ref.CardWidth, ref.CardHeight)
	}
	var footprints [2][5]model.Rect
	for slot, pocket := range ref.Pockets {
		for sideIndex, side := range []struct {
			name   string
			offset model.Point
		}{{"front", p.FrontOffset}, {"back", p.BackOffset}} {
			r, fits := jigCardRect(pocket, ref, side.offset)
			if !fits {
				return ref, fmt.Errorf("jig %s offset places slot %d outside its pocket or canvas", side.name, slot+1)
			}
			footprint := outer(r, p.Geometry.Bleed)
			if footprint.X < 0 || footprint.Y < 0 || footprint.X > ref.PageWidth-footprint.Width || footprint.Y > ref.PageHeight-footprint.Height {
				return ref, fmt.Errorf("jig %s slot %d bleed footprint exceeds canvas", side.name, slot+1)
			}
			for previous, other := range footprints[sideIndex][:slot] {
				if intersects(footprint, other) {
					return ref, fmt.Errorf("jig %s slots %d and %d bleed footprints overlap", side.name, previous+1, slot+1)
				}
			}
			footprints[sideIndex][slot] = footprint
			for _, exclusion := range p.Profile.Exclusions {
				if intersects(footprint, exclusion) {
					return ref, fmt.Errorf("jig %s slot %d intersects an exclusion; fixed pockets cannot be dropped", side.name, slot+1)
				}
			}
		}
	}
	return ref, nil
}

func layoutJig(p model.Project) (model.LayoutResult, error) {
	r := model.LayoutResult{Sheets: []model.Sheet{}, CutSheets: []model.Sheet{}}
	ref, err := validateJigLayout(p)
	if err != nil {
		return r, err
	}
	r.Columns, r.Rows, r.Capacity = len(ref.Pockets), 1, len(ref.Pockets)
	r.Reason = "Pre-cut workflow: nine blank cards per A4 cut sheet, then five fixed jig pockets per print batch. Flip each card individually into the same pocket for its back."
	slots := make([]model.Placement, len(ref.Pockets))
	for i, pocket := range ref.Pockets {
		front, _ := jigCardRect(pocket, ref, p.FrontOffset)
		back, _ := jigCardRect(pocket, ref, p.BackOffset)
		slots[i] = model.Placement{Slot: i, Front: front, Back: back}
	}
	n := 0
	for _, card := range p.Cards {
		for copy := range card.Quantity {
			if n%r.Capacity == 0 {
				r.Sheets = append(r.Sheets, model.Sheet{Index: len(r.Sheets) + 1, Placements: []model.Placement{}})
			}
			if n%9 == 0 {
				r.CutSheets = append(r.CutSheets, model.Sheet{Index: len(r.CutSheets) + 1, Placements: []model.Placement{}})
			}
			v := slots[n%r.Capacity]
			v.CardID, v.Copy = card.ID, copy+1
			v.CutSheet, v.CutSlot = n/9+1, n%9
			batch := len(r.Sheets) - 1
			r.Sheets[batch].Placements = append(r.Sheets[batch].Placements, v)
			cut := v
			cut.Slot = v.CutSlot
			cut.Front = model.Rect{X: 7500 + (v.CutSlot%3)*66000, Y: 13500 + (v.CutSlot/3)*91000, Width: ref.CardWidth, Height: ref.CardHeight}
			cut.Back = cut.Front
			sheet := len(r.CutSheets) - 1
			r.CutSheets[sheet].Placements = append(r.CutSheets[sheet].Placements, cut)
			n++
		}
	}
	return r, nil
}
