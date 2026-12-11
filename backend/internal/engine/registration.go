package engine

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/png"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
	"github.com/heph2/lorebound-print-studio/backend/internal/registration"
	xdraw "golang.org/x/image/draw"
)

type registrationPatch struct {
	rect  image.Rectangle
	image image.Image
}

// Decode and quality-resample the original RGB patches once per export. Absolute
// rounded edges are shared by every ink channel; artwork offsets never enter here.
func registrationPatches(ctx context.Context, p model.Project) ([]registrationPatch, error) {
	if err := validateRegistration(p.Profile); err != nil {
		return nil, err
	}
	ref, ok := registration.Lookup(p.Profile.Registration)
	if !ok {
		return nil, nil
	}
	patches := make([]registrationPatch, 0, len(ref.Marks))
	for _, mark := range ref.Marks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := registration.ReadFile(ref.ID, mark.File)
		if err != nil {
			return nil, err
		}
		src, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("registration patch %s: %w", mark.File, err)
		}
		r := pixelRect(mark.Rect, p.DPI)
		dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		patches = append(patches, registrationPatch{rect: r, image: dst})
	}
	return patches, nil
}

func paintRegistration(dst draw.Image, patches []registrationPatch, side, layer string) {
	if side != "front" {
		return
	}
	for _, patch := range patches {
		switch layer {
		case "color":
			draw.Draw(dst, patch.rect, patch.image, patch.image.Bounds().Min, draw.Src)
		case "white":
			draw.Draw(dst, patch.rect, image.White, image.Point{}, draw.Src)
		case "varnish":
			draw.Draw(dst, patch.rect, image.Black, image.Point{}, draw.Src)
		}
	}
}
