package engine

import (
	"fmt"
	"strings"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

// Classic closed POLYLINE entities keep the cut file compatible with Basic
// Edition. Coordinates are millimetres, Y-up; no page border is a cutting entity.
// Quarter-rounds are exact circular bulges, not faceted approximations.
func precutDXF(p model.Project, sheet model.Sheet) string {
	var b strings.Builder
	b.WriteString("0\nSECTION\n2\nHEADER\n9\n$ACADVER\n1\nAC1009\n9\n$EXTMIN\n10\n0\n20\n0\n30\n0\n9\n$EXTMAX\n10\n210\n20\n297\n30\n0\n0\nENDSEC\n0\nSECTION\n2\nENTITIES\n")
	for _, v := range sheet.Placements {
		r := v.Front
		x, y := float64(r.X)/1000, float64(p.Profile.PageHeight-r.Y-r.Height)/1000
		w, h, radius := float64(r.Width)/1000, float64(r.Height)/1000, float64(p.Geometry.Radius)/1000
		b.WriteString("0\nPOLYLINE\n8\nCUT\n66\n1\n70\n1\n10\n0\n20\n0\n30\n0\n")
		vertex := func(x, y, bulge float64) {
			fmt.Fprintf(&b, "0\nVERTEX\n8\nCUT\n10\n%.6f\n20\n%.6f\n30\n0\n42\n%.12f\n", x, y, bulge)
		}
		if radius == 0 {
			vertex(x, y, 0)
			vertex(x+w, y, 0)
			vertex(x+w, y+h, 0)
			vertex(x, y+h, 0)
		} else {
			const quarterCircle = 0.4142135623730950488 // tan(pi/8)
			if w > 2*radius {
				vertex(x+radius, y, 0)
			}
			vertex(x+w-radius, y, quarterCircle)
			if h > 2*radius {
				vertex(x+w, y+radius, 0)
			}
			vertex(x+w, y+h-radius, quarterCircle)
			if w > 2*radius {
				vertex(x+w-radius, y+h, 0)
			}
			vertex(x+radius, y+h, quarterCircle)
			if h > 2*radius {
				vertex(x, y+h-radius, 0)
			}
			vertex(x, y+radius, quarterCircle)
		}
		b.WriteString("0\nSEQEND\n8\nCUT\n")
	}
	b.WriteString("0\nENDSEC\n0\nEOF\n")
	return b.String()
}
