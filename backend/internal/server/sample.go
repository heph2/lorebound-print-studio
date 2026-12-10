package server

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

// Geometric artwork authored for this project: no third-party trading-card art.
func sampleArtwork(index int) []byte {
	w, h := 360, 504
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	palette := []color.NRGBA{{63, 71, 122, 255}, {110, 70, 126, 255}, {37, 103, 103, 255}, {143, 83, 60, 255}, {82, 104, 59, 255}, {122, 74, 89, 255}, {49, 87, 135, 255}, {118, 99, 47, 255}, {80, 74, 113, 255}}
	base := palette[index%len(palette)]
	draw.Draw(img, img.Bounds(), image.NewUniform(base), image.Point{}, draw.Src)
	light := color.NRGBA{242, 226, 185, 255}
	for y := 70; y < 370; y++ {
		for x := 30; x < 330; x++ {
			dx, dy := x-180, y-220
			if dx*dx+dy*dy < 130*130 && dx*dx+dy*dy > 105*105 {
				img.SetNRGBA(x, y, light)
			}
			if (x+y+index*17)%61 < 2 {
				img.SetNRGBA(x, y, color.NRGBA{base.R + 30, base.G + 30, base.B + 30, 255})
			}
		}
	}
	// Up-pointing, left-biased arrow and binary slot badge expose accidental mirroring.
	for y := 22; y < 90; y++ {
		for x := 20; x < 85; x++ {
			if y < 55 && x > 52-(y-22) && x < 52+(y-22) || y >= 55 && x > 43 && x < 61 {
				img.SetNRGBA(x, y, light)
			}
		}
	}
	for bit := range 4 {
		if (index+1)&(1<<bit) != 0 {
			draw.Draw(img, image.Rect(36+bit*65, 425, 78+bit*65, 464), image.NewUniform(light), image.Point{}, draw.Src)
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, img)
	return out.Bytes()
}
func (s *Server) sample(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.getProject(r.PathValue("id"))
	if err == nil {
		err = revisionQuery(r, p)
	}
	if err != nil {
		failure(w, err)
		return
	}
	back, err := s.storeAsset("geometric-back.png", sampleArtwork(7))
	if err != nil {
		failure(w, err)
		return
	}
	if p.DefaultBack == "" {
		p.DefaultBack = back.ID
	}
	for i := range 9 {
		a, err := s.storeAsset(fmt.Sprintf("geometric-%02d.png", i+1), sampleArtwork(i))
		if err != nil {
			failure(w, err)
			return
		}
		side := model.DefaultSide()
		side.Artwork = a.ID
		p.Cards = append(p.Cards, model.Card{ID: uuid.NewString(), Name: fmt.Sprintf("Geometria %02d", i+1), Quantity: 1, Front: side, Back: model.DefaultSide()})
	}
	p, err = s.saveProject(p, false)
	if err != nil {
		failure(w, err)
		return
	}
	jsonResponse(w, 200, p)
}
