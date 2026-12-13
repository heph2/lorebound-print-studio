// Package importer maps bounded, untrusted image uploads to cards without changing a project.
// Limits apply to the entire import: 128 MiB input, 256 MiB expanded content,
// 1000 expanded entries (including directories), and 50 million pixels per image.
// Store must validate raster metadata and persist originals, not mutate project state.
package importer

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

const (
	MaxInputBytes    int64 = 128 << 20
	MaxExpandedBytes int64 = 256 << 20
	MaxFiles               = 1000
	MaxPixels              = 50_000_000
)

type File struct {
	Name string
	Data []byte
}

type Result struct {
	Cards    []model.Card
	Assets   []model.Asset
	Warnings []string
}

type entry struct {
	name  string
	label string
	data  []byte
}

type source struct {
	name    string
	entries map[string]*entry
}

type sidePlan struct {
	artwork, white, varnish *entry
	sourceCrop              *model.SourceCrop
}
type cardPlan struct {
	id, name, order string
	quantity        int
	front, back     sidePlan
}

// Import returns no cards or assets on failure. The caller must commit the result
// transactionally; failed storage may leave unreferenced content-addressed blobs.
// All archive structure and layer pairing are checked before the first store call.
func Import(ctx context.Context, files []File, store func(string, []byte) (model.Asset, error)) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if store == nil {
		return Result{}, fmt.Errorf("image store is required")
	}
	sources, warnings, err := collect(ctx, files)
	if err != nil {
		return Result{}, err
	}
	plans := []cardPlan{}
	ids := map[string]string{}
	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		mapped, notes, err := mapSource(ctx, src)
		if err != nil {
			return Result{}, err
		}
		warnings = append(warnings, notes...)
		if len(mapped) > MaxFiles-len(plans) {
			return Result{}, fmt.Errorf("%s: import exceeds %d cards", src.name, MaxFiles)
		}
		for i := range mapped {
			p := &mapped[i]
			if p.id == "" {
				p.id = uuid.NewString()
			} else {
				parsed, err := uuid.Parse(p.id)
				if err != nil || parsed == uuid.Nil {
					return Result{}, fmt.Errorf("%s: card %q has an invalid UUID %q", src.name, p.name, p.id)
				}
				p.id = parsed.String()
			}
			if previous, exists := ids[p.id]; exists {
				return Result{}, fmt.Errorf("%s: card %q repeats UUID used by %q", src.name, p.name, previous)
			}
			ids[p.id] = p.name
		}
		plans = append(plans, mapped...)
	}
	if len(plans) == 0 {
		return Result{}, fmt.Errorf("no supported card artwork found; import PNG, JPEG, WebP or TIFF images")
	}
	sort.SliceStable(plans, func(i, j int) bool {
		if plans[i].name != plans[j].name {
			return naturalLess(plans[i].name, plans[j].name)
		}
		return naturalLess(plans[i].order, plans[j].order)
	})

	used := map[*entry]bool{}
	for _, p := range plans {
		for _, e := range []*entry{p.front.artwork, p.front.white, p.front.varnish, p.back.artwork, p.back.white, p.back.varnish} {
			if e != nil {
				used[e] = true
			}
		}
	}
	ordered := make([]*entry, 0, len(used))
	for e := range used {
		ordered = append(ordered, e)
	}
	sort.Slice(ordered, func(i, j int) bool { return naturalLess(ordered[i].label, ordered[j].label) })
	result := Result{Cards: []model.Card{}, Assets: []model.Asset{}, Warnings: warnings}
	assets := map[*entry]model.Asset{}
	type storedAsset struct {
		asset model.Asset
		label string
	}
	byHash := map[[32]byte]storedAsset{}
	for _, e := range ordered {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		hash := sha256.Sum256(e.data)
		if existing, ok := byHash[hash]; ok {
			assets[e] = existing.asset
			result.Warnings = append(result.Warnings, fmt.Sprintf("Duplicate %q reuses the asset from %q (identical SHA-256).", e.label, existing.label))
			continue
		}
		asset, err := store(e.name, e.data)
		if err != nil {
			return Result{}, fmt.Errorf("%s: %w", e.label, err)
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if asset.ID == "" {
			return Result{}, fmt.Errorf("%s: image store returned an empty asset ID", e.label)
		}
		if asset.Width <= 0 || asset.Height <= 0 || asset.Width > MaxPixels/asset.Height {
			return Result{}, fmt.Errorf("%s: invalid image dimensions %dx%d; maximum is %d pixels", e.label, asset.Width, asset.Height, MaxPixels)
		}
		byHash[hash] = storedAsset{asset, e.label}
		assets[e] = asset
		result.Assets = append(result.Assets, asset)
	}
	for _, p := range plans {
		for _, s := range []struct {
			label string
			plan  sidePlan
		}{{"front", p.front}, {"back", p.back}} {
			if s.plan.sourceCrop == nil {
				continue
			}
			asset := assets[s.plan.artwork]
			if !s.plan.sourceCrop.ValidWithin(asset.Width, asset.Height) {
				return Result{}, fmt.Errorf("card %q %s.source_crop is outside oriented artwork %q (%d x %d pixels)", p.name, s.label, s.plan.artwork.label, asset.Width, asset.Height)
			}
		}
	}
	makeSide := func(p sidePlan) model.Side {
		side := model.DefaultSide()
		if p.artwork != nil {
			side.Artwork = assets[p.artwork].ID
			if p.sourceCrop != nil {
				side.SourceCrop = p.sourceCrop
				side.BleedMode = "source"
			}
		}
		if p.white != nil {
			side.White = assets[p.white].ID
			side.WhiteMode = "imported"
		}
		if p.varnish != nil {
			side.Varnish = assets[p.varnish].ID
			side.VarnishMode = "imported"
		}
		return side
	}
	for _, p := range plans {
		result.Cards = append(result.Cards, model.Card{ID: p.id, Name: p.name, Quantity: p.quantity, Front: makeSide(p.front), Back: makeSide(p.back)})
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return result, nil
}

// Compare digit runs without integer conversion, including numbers too large for int.
func naturalLess(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i] >= '0' && a[i] <= '9' && b[j] >= '0' && b[j] <= '9' {
			ai, bj := i, j
			for i < len(a) && a[i] >= '0' && a[i] <= '9' {
				i++
			}
			for j < len(b) && b[j] >= '0' && b[j] <= '9' {
				j++
			}
			az, bz := ai, bj
			for az < i && a[az] == '0' {
				az++
			}
			for bz < j && b[bz] == '0' {
				bz++
			}
			if i-az != j-bz {
				return i-az < j-bz
			}
			if a[az:i] != b[bz:j] {
				return a[az:i] < b[bz:j]
			}
			if i-ai != j-bj {
				return i-ai < j-bj
			}
			continue
		}
		ac, bc := a[i], b[j]
		if ac >= 'A' && ac <= 'Z' {
			ac += 'a' - 'A'
		}
		if bc >= 'A' && bc <= 'Z' {
			bc += 'a' - 'A'
		}
		if ac != bc {
			return ac < bc
		}
		i++
		j++
	}
	if i != len(a) || j != len(b) {
		return i == len(a)
	}
	return a < b
}
