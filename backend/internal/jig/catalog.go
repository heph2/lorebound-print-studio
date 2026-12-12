// Package jig describes measured fixtures, not machine-calibrated coordinates.
package jig

import "github.com/heph2/lorebound-print-studio/backend/internal/model"

const ID = "fusion-omni-mini-5-v1"

// Profile coordinates are integer micrometres from the insert's top-left,
// with the circular finger notches at the top. They are NOT bed coordinates.
type Profile struct {
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Version          int          `json:"version"`
	PageWidth        int          `json:"page_width"`
	PageHeight       int          `json:"page_height"`
	CardWidth        int          `json:"card_width"`
	CardHeight       int          `json:"card_height"`
	PocketDepth      int          `json:"pocket_depth"`
	StockThickness   int          `json:"stock_thickness"`
	InsertThickness  int          `json:"insert_thickness"`
	Pockets          []model.Rect `json:"pockets"`
	SourceSHA256     string       `json:"source_sha256"`
	SourceFilename   string       `json:"source_filename"`
	HardwareVerified bool         `json:"hardware_verified"`
}

var mini = Profile{
	ID: ID, Name: "Fusion · Omni Mini · 5 carte", Version: 1,
	PageWidth: 324000, PageHeight: 107900,
	CardWidth: 63000, CardHeight: 88000,
	PocketDepth: 700, StockThickness: 375, InsertThickness: 5000,
	Pockets: []model.Rect{
		{X: 1250, Y: 13600, Width: 63300, Height: 88300},
		{X: 65800, Y: 13600, Width: 63300, Height: 88300},
		{X: 130350, Y: 13600, Width: 63300, Height: 88300},
		{X: 194900, Y: 13600, Width: 63300, Height: 88300},
		{X: 259450, Y: 13600, Width: 63300, Height: 88300},
	},
	SourceSHA256:     "aa0050b5ee58a089421d9373b57e571d80ea746be11a48e8d656272791ce1b7e",
	SourceFilename:   "Jig Omni.step",
	HardwareVerified: false,
}

func Lookup(id string) (Profile, bool) {
	if id != ID {
		return Profile{}, false
	}
	p := mini
	p.Pockets = append([]model.Rect(nil), mini.Pockets...)
	return p, true
}

func Catalog() []Profile {
	p, _ := Lookup(ID)
	return []Profile{p}
}
