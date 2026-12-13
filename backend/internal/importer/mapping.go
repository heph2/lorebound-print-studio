package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

type manifestDocument struct {
	Cards []manifestCard `json:"cards"`
}
type manifestCard struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Quantity *int          `json:"quantity"`
	Front    *manifestSide `json:"front"`
	Back     *manifestSide `json:"back"`
}
type manifestSide struct {
	Artwork    string            `json:"artwork"`
	White      string            `json:"white"`
	Varnish    string            `json:"varnish"`
	SourceCrop *model.SourceCrop `json:"source_crop,omitempty"`
}

func mapSource(ctx context.Context, src source) ([]cardPlan, []string, error) {
	names := make([]string, 0, len(src.entries))
	for name := range src.entries {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return naturalLess(names[i], names[j]) })
	var manifest *entry
	for _, name := range names {
		if strings.EqualFold(name, "manifest.json") {
			if manifest != nil {
				return nil, nil, fmt.Errorf("%q and %q: multiple manifests make the mapping ambiguous", manifest.label, src.entries[name].label)
			}
			manifest = src.entries[name]
		}
	}
	if manifest != nil {
		return mapManifest(ctx, src, manifest, names)
	}
	warnings := []string{}
	groups := map[string]*cardPlan{}
	keys := []string{}
	for _, name := range names {
		e := src.entries[name]
		if !supportedImage(name) {
			warnings = append(warnings, fmt.Sprintf("Ignored %q: unsupported extension; not parsed as artwork.", e.label))
			continue
		}
		key, side, layer := filenameRole(name)
		if key == "" || strings.HasSuffix(key, "/") {
			return nil, nil, fmt.Errorf("%q: missing card name before side/layer suffix", e.label)
		}
		p := groups[key]
		if p == nil {
			p = &cardPlan{name: key, order: src.name + ":" + key, quantity: 1}
			groups[key] = p
			keys = append(keys, key)
		}
		target := &p.front
		if side == "back" {
			target = &p.back
		}
		slot := &target.artwork
		if layer == "white" {
			slot = &target.white
		}
		if layer == "varnish" {
			slot = &target.varnish
		}
		if *slot != nil {
			return nil, nil, fmt.Errorf("%q and %q both map to card %q %s %s; supply an explicit manifest or rename files", (*slot).label, e.label, key, side, layer)
		}
		*slot = e
	}
	sort.Slice(keys, func(i, j int) bool { return naturalLess(keys[i], keys[j]) })
	plans := make([]cardPlan, 0, len(keys))
	for _, key := range keys {
		p := groups[key]
		if p.front.artwork == nil {
			return nil, nil, fmt.Errorf("%q: card %q has no front artwork; add %s.front.png or an explicit manifest", firstLayer(*p), key, key)
		}
		if p.back.artwork == nil && (p.back.white != nil || p.back.varnish != nil) {
			return nil, nil, fmt.Errorf("%q: card %q has unpaired back masks; add back artwork or explicitly map masks to an inherited default back in manifest.json", firstSideLayer(p.back), key)
		}
		plans = append(plans, *p)
	}
	return plans, warnings, nil
}

func firstSideLayer(s sidePlan) string {
	for _, e := range []*entry{s.artwork, s.white, s.varnish} {
		if e != nil {
			return e.label
		}
	}
	return ""
}
func firstLayer(p cardPlan) string {
	if label := firstSideLayer(p.front); label != "" {
		return label
	}
	return firstSideLayer(p.back)
}

func filenameRole(name string) (key, side, layer string) {
	stem := strings.TrimSuffix(name, path.Ext(name))
	lower := strings.ToLower(stem)
	for _, s := range []string{"front", "back"} {
		for _, l := range []string{"white", "varnish"} {
			suffix := "." + s + "." + l
			if strings.HasSuffix(lower, suffix) {
				return stem[:len(stem)-len(suffix)], s, l
			}
		}
		if strings.HasSuffix(lower, "."+s) {
			return stem[:len(stem)-len(s)-1], s, "artwork"
		}
	}
	return stem, "front", "artwork"
}

func mapManifest(ctx context.Context, src source, manifest *entry, names []string) ([]cardPlan, []string, error) {
	if err := checkJSON(ctx, manifest.data); err != nil {
		return nil, nil, fmt.Errorf("%q: invalid manifest: %w", manifest.label, err)
	}
	decoder := json.NewDecoder(cancelReader{ctx: ctx, reader: bytes.NewReader(manifest.data)})
	decoder.DisallowUnknownFields()
	var doc manifestDocument
	if err := decoder.Decode(&doc); err != nil {
		return nil, nil, fmt.Errorf("%q: invalid manifest: %w", manifest.label, err)
	}
	if len(doc.Cards) == 0 {
		return nil, nil, fmt.Errorf("%q: manifest must contain at least one card", manifest.label)
	}
	if len(doc.Cards) > MaxFiles {
		return nil, nil, fmt.Errorf("%q: manifest exceeds %d cards", manifest.label, MaxFiles)
	}
	used := map[*entry]bool{manifest: true}
	resolve := func(ref string, cardName, field string) (*entry, error) {
		if ref == "" {
			return nil, nil
		}
		if err := validPath(ref, false); err != nil {
			return nil, fmt.Errorf("%q: card %q %s path %q: %w", manifest.label, cardName, field, ref, err)
		}
		if !supportedImage(ref) {
			return nil, fmt.Errorf("%q: card %q %s references %q; only PNG, JPEG, WebP and TIFF artwork is supported", manifest.label, cardName, field, ref)
		}
		e := src.entries[ref]
		if e == nil {
			return nil, fmt.Errorf("%q: card %q %s references missing file %q (paths are case-sensitive)", manifest.label, cardName, field, ref)
		}
		used[e] = true
		return e, nil
	}
	plans := make([]cardPlan, 0, len(doc.Cards))
	for i, card := range doc.Cards {
		name := strings.TrimSpace(card.Name)
		if name == "" {
			if card.Front != nil {
				name, _, _ = filenameRole(card.Front.Artwork)
			}
			if name == "" {
				name = fmt.Sprintf("card %d", i+1)
			}
		}
		if card.Front == nil || card.Front.Artwork == "" {
			return nil, nil, fmt.Errorf("%q: card %q requires front.artwork", manifest.label, name)
		}
		quantity := 1
		if card.Quantity != nil {
			quantity = *card.Quantity
		}
		if quantity <= 0 {
			return nil, nil, fmt.Errorf("%q: card %q quantity must be a positive integer", manifest.label, name)
		}
		p := cardPlan{id: card.ID, name: name, order: fmt.Sprintf("%s:%06d", src.name, i), quantity: quantity}
		for _, s := range []struct {
			label  string
			input  *manifestSide
			output *sidePlan
		}{{"front", card.Front, &p.front}, {"back", card.Back, &p.back}} {
			if s.input == nil {
				continue
			}
			if crop := s.input.SourceCrop; crop != nil {
				if s.input.Artwork == "" {
					return nil, nil, fmt.Errorf("%q: card %q %s.source_crop requires artwork on that side", manifest.label, name, s.label)
				}
				if crop.X < 0 || crop.Y < 0 || crop.Width <= 0 || crop.Height <= 0 {
					return nil, nil, fmt.Errorf("%q: card %q %s.source_crop requires nonnegative origins and positive integer dimensions", manifest.label, name, s.label)
				}
				s.output.sourceCrop = crop
			}
			for _, layer := range []struct {
				name, ref string
				target    **entry
			}{{"artwork", s.input.Artwork, &s.output.artwork}, {"white", s.input.White, &s.output.white}, {"varnish", s.input.Varnish, &s.output.varnish}} {
				e, err := resolve(layer.ref, name, s.label+"."+layer.name)
				if err != nil {
					return nil, nil, err
				}
				*layer.target = e
			}
		}
		plans = append(plans, p)
	}
	warnings := []string{}
	for _, name := range names {
		e := src.entries[name]
		if !used[e] {
			warnings = append(warnings, fmt.Sprintf("Ignored %q: not referenced by %s.", e.label, manifest.name))
		}
	}
	return plans, warnings, nil
}

// encoding/json otherwise accepts duplicate object keys and silently overwrites
// earlier mappings. Refuse them, including escaped spellings of the same key.
func checkJSON(ctx context.Context, data []byte) error {
	decoder := json.NewDecoder(cancelReader{ctx: ctx, reader: bytes.NewReader(data)})
	if err := checkJSONValue(decoder, 0); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("unexpected trailing JSON value")
	}
	return nil
}
func checkJSONValue(decoder *json.Decoder, depth int) error {
	if depth > 64 {
		return fmt.Errorf("manifest JSON nesting exceeds 64 levels")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok {
				return fmt.Errorf("expected object key")
			}
			if seen[strings.ToLower(name)] {
				return fmt.Errorf("duplicate field %q", name)
			}
			seen[strings.ToLower(name)] = true
			if err := checkJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
	case '[':
		for decoder.More() {
			if err := checkJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
	_, err = decoder.Token()
	return err
}
