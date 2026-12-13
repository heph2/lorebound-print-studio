package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"path/filepath"
	"regexp"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

var assetID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func oriented(path string) (*vips.ImageRef, error) {
	im, err := vips.NewImageFromFile(path)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (*vips.ImageRef, error) { im.Close(); return nil, e }
	if im.Width() <= 0 || im.Height() <= 0 || int64(im.Width())*int64(im.Height()) > 50000000 {
		return fail(fmt.Errorf("source exceeds 50 megapixels"))
	}
	if err = im.AutoRotate(); err != nil {
		return fail(err)
	}
	return im, nil
}
func normalized(path string) (*vips.ImageRef, error) {
	im, err := oriented(path)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (*vips.ImageRef, error) { im.Close(); return nil, e }
	if err = im.TransformICCProfile(vips.SRGBIEC6196621ICCProfilePath); err != nil {
		return fail(fmt.Errorf("sRGB normalization: %w", err))
	}
	if err = im.ToColorSpace(vips.InterpretationSRGB); err != nil {
		return fail(err)
	}
	return im, nil
}

// Preview and export deliberately share EXIF and embedded-profile normalization.
func Preview(path string) ([]byte, error) {
	im, err := normalized(path)
	if err != nil {
		return nil, err
	}
	defer im.Close()
	if max(im.Width(), im.Height()) > 1400 {
		if err = im.Resize(1400/float64(max(im.Width(), im.Height())), vips.KernelLanczos3); err != nil {
			return nil, err
		}
	}
	b, _, err := im.ExportPng(nil)
	return b, err
}
func resized(im *vips.ImageRef, w, h int) (image.Image, error) {
	if im.Width() != w || im.Height() != h {
		if err := im.ResizeWithVScale(float64(w)/float64(im.Width()), float64(h)/float64(im.Height()), vips.KernelLanczos3); err != nil {
			return nil, err
		}
	}
	b, _, err := im.ExportPng(nil)
	if err != nil {
		return nil, err
	}
	out, err := png.Decode(bytes.NewReader(b))
	return out, err
}

// Coverage channels are unassociated data, not color. Resample grayscale/RGB
// independently from alpha: color-style premultiply/unpremultiply introduces
// quantization into coverage (even a solid-white mask can become 254).
// Alpha uses float filtering and the original cast, matching artwork's alpha
// path without allowing its values to change the coverage samples.
func resizedCoverage(im *vips.ImageRef, w, h int) (image.Image, error) {
	if !im.HasAlpha() || im.Width() == w && im.Height() == h {
		return resized(im, w, h)
	}
	format := im.BandFormat()
	alpha, err := im.ExtractBandToImage(im.Bands()-1, 1)
	if err != nil {
		return nil, err
	}
	defer alpha.Close()
	if err = im.ExtractBand(0, im.Bands()-1); err != nil {
		return nil, err
	}
	if err = alpha.Cast(vips.BandFormatFloat); err != nil {
		return nil, err
	}
	if err = alpha.ResizeWithVScale(float64(w)/float64(alpha.Width()), float64(h)/float64(alpha.Height()), vips.KernelLanczos3); err != nil {
		return nil, err
	}
	if err = alpha.Cast(format); err != nil {
		return nil, err
	}
	if err = im.ResizeWithVScale(float64(w)/float64(im.Width()), float64(h)/float64(im.Height()), vips.KernelLanczos3); err != nil {
		return nil, err
	}
	if err = im.BandJoin(alpha); err != nil {
		return nil, err
	}
	data, _, err := im.ExportPng(nil)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}

// Pixel edges are derived from absolute canonical boundaries, never accumulated rounded widths.
func pixelRect(r model.Rect, dpi int) image.Rectangle {
	return image.Rect(pixels(r.X, dpi), pixels(r.Y, dpi), pixels(r.X+r.Width, dpi), pixels(r.Y+r.Height, dpi))
}
func reflectIndex(i, n int) int {
	if n <= 1 {
		return 0
	}
	i = ((i % (2 * n)) + 2*n) % (2 * n)
	if i >= n {
		i = 2*n - 1 - i
	}
	return i
}
func sample(im image.Image, x, y int, bleed string) color.NRGBA {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	if x < 0 || y < 0 || x >= w || y >= h {
		switch bleed {
		case "extend":
			x = max(0, min(w-1, x))
			y = max(0, min(h-1, y))
		case "mirror":
			x = reflectIndex(x, w)
			y = reflectIndex(y, h)
		default:
			return color.NRGBA{}
		}
	}
	switch m := im.(type) {
	case *image.NRGBA:
		return m.NRGBAAt(b.Min.X+x, b.Min.Y+y)
	case *image.RGBA:
		c := m.RGBAAt(b.Min.X+x, b.Min.Y+y)
		if c.A == 255 {
			return color.NRGBA{R: c.R, G: c.G, B: c.B, A: 255}
		}
		if c.A == 0 {
			return color.NRGBA{}
		}
		return color.NRGBA{R: uint8(uint32(c.R) * 255 / uint32(c.A)), G: uint8(uint32(c.G) * 255 / uint32(c.A)), B: uint8(uint32(c.B) * 255 / uint32(c.A)), A: c.A}
	case *image.Gray:
		c := m.GrayAt(b.Min.X+x, b.Min.Y+y).Y
		return color.NRGBA{R: c, G: c, B: c, A: 255}
	}
	return color.NRGBAModel.Convert(im.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
}
func roundedContains(x, y float64, r model.Rect, radius float64) bool {
	if x < float64(r.X) || y < float64(r.Y) || x >= float64(r.X+r.Width) || y >= float64(r.Y+r.Height) {
		return false
	}
	if radius <= 0 {
		return true
	}
	cx := math.Max(float64(r.X)+radius, math.Min(x, float64(r.X+r.Width)-radius))
	cy := math.Max(float64(r.Y)+radius, math.Min(y, float64(r.Y+r.Height)-radius))
	return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= radius*radius
}

func paint(ctx context.Context, dst draw.Image, p model.Project, r model.Rect, s model.Side, layer, dir string, assets map[string]model.Asset) error {
	if s.Artwork == "" {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	maskMode, invert, id := "", false, s.Artwork
	if layer != "color" {
		maskMode = mode(s.WhiteMode, "empty")
		invert = s.WhiteInvert
		id = s.White
		if layer == "varnish" {
			maskMode = mode(s.VarnishMode, "empty")
			invert = s.VarnishInvert
			id = s.Varnish
		}
		if maskMode == "empty" && !invert {
			return nil
		}
		if maskMode == "alpha" {
			id = s.Artwork
		}
	}
	a, ok := assets[s.Artwork]
	if !ok || a.Width <= 0 || a.Height <= 0 {
		return fmt.Errorf("invalid source metadata")
	}
	cut := pixelRect(r, p.DPI)
	bleedRect := outer(r, p.Geometry.Bleed)
	area := pixelRect(bleedRect, p.DPI)
	target := cut
	if mode(s.BleedMode, "extend") == "scale" {
		target = area
	}
	scale := 1.0
	// Orientation is taken from normalized libvips input; supplied metadata can be raw EXIF dimensions.
	if !assetID.MatchString(s.Artwork) {
		return fmt.Errorf("invalid artwork ID")
	}
	source, err := normalized(filepath.Join(dir, s.Artwork))
	if err != nil {
		return err
	}
	defer func() {
		if source != nil {
			source.Close()
		}
	}()
	sw, sh := source.Width(), source.Height()
	tw, th := sw, sh
	if s.SourceCrop != nil {
		if !s.SourceCrop.ValidWithin(sw, sh) {
			return fmt.Errorf("source_crop must be within oriented artwork dimensions %dx%d", sw, sh)
		}
		tw, th = s.SourceCrop.Width, s.SourceCrop.Height
	} else if s.BleedMode == "source" {
		return fmt.Errorf("source bleed requires source_crop")
	}
	scale = math.Max(float64(target.Dx())/float64(tw), float64(target.Dy())/float64(th))
	if mode(s.Fit, "fill") == "fit" {
		scale = math.Min(float64(target.Dx())/float64(tw), float64(target.Dy())/float64(th))
	}
	w, h := max(1, int(math.Round(float64(sw)*scale))), max(1, int(math.Round(float64(sh)*scale)))
	if int64(w)*int64(h) > 50000000 {
		return fmt.Errorf("resampled source exceeds 50 megapixels; extreme aspect ratio refused")
	}
	var src image.Image
	if maskMode == "imported" {
		source.Close()
		source = nil
		if !assetID.MatchString(id) {
			return fmt.Errorf("invalid mask asset ID")
		}
		source, err = oriented(filepath.Join(dir, id))
		if err != nil {
			return err
		}
		if int64(source.Width())*int64(sh) != int64(source.Height())*int64(sw) {
			return fmt.Errorf("imported mask must have the same oriented aspect ratio as artwork")
		}
	}
	if layer == "color" || maskMode == "alpha" || maskMode == "imported" {
		if maskMode == "imported" {
			src, err = resizedCoverage(source, w, h)
		} else {
			src, err = resized(source, w, h)
		}
		if err != nil {
			return err
		}
	}
	source.Close()
	source = nil
	originX, originY := target.Min.X+(target.Dx()-w)/2, target.Min.Y+(target.Dy()-h)/2
	if s.SourceCrop != nil {
		trimW := int(math.Round(float64(tw) * scale))
		trimH := int(math.Round(float64(th) * scale))
		originX = target.Min.X + (target.Dx()-trimW)/2 - int(math.Round(float64(s.SourceCrop.X)*scale))
		originY = target.Min.Y + (target.Dy()-trimH)/2 - int(math.Round(float64(s.SourceCrop.Y)*scale))
	}
	bleedMode := mode(s.BleedMode, "extend")
	colorDst, _ := dst.(*image.NRGBA)
	grayDst, _ := dst.(*image.Gray)
	if layer == "color" && colorDst == nil || layer != "color" && grayDst == nil {
		return fmt.Errorf("unsupported raster canvas")
	}
	area = area.Intersect(dst.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := area.Min.X; x < area.Max.X; x++ {
			ux, uy := (float64(x)+0.5)*25400/float64(p.DPI), (float64(y)+0.5)*25400/float64(p.DPI)
			clipRect, rad := bleedRect, float64(p.Geometry.Radius+p.Geometry.Bleed)
			if bleedMode == "none" {
				clipRect = r
				rad = float64(p.Geometry.Radius)
			}
			if !roundedContains(ux, uy, clipRect, rad) {
				continue
			}
			tx, ty := x, y
			if bleedMode == "extend" {
				tx = max(target.Min.X, min(target.Max.X-1, x))
				ty = max(target.Min.Y, min(target.Max.Y-1, y))
			}
			if bleedMode == "mirror" {
				tx = target.Min.X + reflectIndex(x-target.Min.X, target.Dx())
				ty = target.Min.Y + reflectIndex(y-target.Min.Y, target.Dy())
			}
			// Native bleed never invents pixels beyond the original image, even
			// for full or inverted coverage modes.
			if bleedMode == "source" && (x < originX || y < originY || x >= originX+w || y >= originY+h) {
				continue
			}
			var c color.NRGBA
			if src != nil {
				c = sample(src, tx-originX, ty-originY, "none")
			}
			if layer == "color" {
				colorDst.SetNRGBA(x, y, c)
				continue
			}
			v := uint8(0)
			switch maskMode {
			case "full":
				v = 255
			case "alpha":
				v = c.A
			case "imported":
				gray := (uint32(c.R)*19595 + uint32(c.G)*38470 + uint32(c.B)*7471 + 32768) >> 16
				if invert {
					gray = 255 - gray
				}
				v = uint8((gray*uint32(c.A) + 127) / 255)
			}
			if invert && maskMode != "imported" {
				v = 255 - v
			}
			grayDst.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return nil
}

// densityWriter inserts a standards-compliant pixels-per-metre pHYs chunk after IHDR.
type densityWriter struct {
	w      io.Writer
	dpi    int
	header []byte
	ready  bool
}

func (w *densityWriter) Write(p []byte) (int, error) {
	n := len(p)
	if w.ready {
		return w.w.Write(p)
	}
	need := 33 - len(w.header)
	if need > len(p) {
		w.header = append(w.header, p...)
		return n, nil
	}
	w.header = append(w.header, p[:need]...)
	if _, err := w.w.Write(w.header); err != nil {
		return 0, err
	}
	chunk := make([]byte, 21)
	binary.BigEndian.PutUint32(chunk, 9)
	copy(chunk[4:], "pHYs")
	ppm := uint32(math.Round(float64(w.dpi) / 0.0254))
	binary.BigEndian.PutUint32(chunk[8:], ppm)
	binary.BigEndian.PutUint32(chunk[12:], ppm)
	chunk[16] = 1
	binary.BigEndian.PutUint32(chunk[17:], crc32.ChecksumIEEE(chunk[4:17]))
	if _, err := w.w.Write(chunk); err != nil {
		return 0, err
	}
	w.ready = true
	if _, err := w.w.Write(p[need:]); err != nil {
		return 0, err
	}
	return n, nil
}
