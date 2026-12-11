// Package registration embeds measured raster references, not hardware-certified marks.
package registration

import (
	"embed"
	"encoding/json"
	"fmt"

	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

//go:embed assets/*/*
var assets embed.FS

const ReferenceID = "silhouette-a4-87c56d0e-v1"

type Mark struct {
	File string     `json:"file"`
	Rect model.Rect `json:"rect"`
}

type Profile struct {
	ID                     string     `json:"id"`
	Name                   string     `json:"name"`
	PageWidth              int        `json:"page_width"`
	PageHeight             int        `json:"page_height"`
	SourceSHA256           string     `json:"source_sha256"`
	SourceFilename         string     `json:"source_filename"`
	MediaBoxPoints         [4]float64 `json:"media_box_points"`
	HardwareVerified       bool       `json:"hardware_verified"`
	ExclusionZonesVerified bool       `json:"exclusion_zones_verified"`
	Side                   string     `json:"side"`
	Marks                  []Mark     `json:"marks"`
}

var reference = func() Profile {
	data, err := assets.ReadFile("assets/" + ReferenceID + "/profile.json")
	if err != nil {
		panic(err)
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		panic(err)
	}
	return p
}()

func Catalog() []Profile {
	p, _ := Lookup(ReferenceID)
	return []Profile{p}
}

func Lookup(id string) (Profile, bool) {
	if id != ReferenceID {
		return Profile{}, false
	}
	p := reference
	p.Marks = append([]Mark(nil), reference.Marks...)
	return p, true
}

// ReadFile exposes only the immutable source and measured marker patches.
func ReadFile(id, name string) ([]byte, error) {
	p, ok := Lookup(id)
	if !ok {
		return nil, fmt.Errorf("unknown registration reference %q", id)
	}
	allowed := name == "reference.pdf"
	for _, mark := range p.Marks {
		allowed = allowed || name == mark.File
	}
	if !allowed {
		return nil, fmt.Errorf("unknown registration reference file %q", name)
	}
	return assets.ReadFile("assets/" + id + "/" + name)
}

// Metadata preserves extraction provenance verbatim for reproducible exports.
func Metadata(id string) ([]byte, error) {
	if _, ok := Lookup(id); !ok {
		return nil, fmt.Errorf("unknown registration reference %q", id)
	}
	return assets.ReadFile("assets/" + id + "/profile.json")
}
