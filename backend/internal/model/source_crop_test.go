package model

import "testing"

func TestSourceCropValidWithin(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, tc := range []struct {
		name          string
		crop          SourceCrop
		width, height int
		want          bool
	}{
		{"full", SourceCrop{Width: 40, Height: 60}, 40, 60, true},
		{"inset", SourceCrop{X: 7, Y: 11, Width: 20, Height: 30}, 40, 60, true},
		{"negative x", SourceCrop{X: -1, Width: 1, Height: 1}, 40, 60, false},
		{"negative y", SourceCrop{Y: -1, Width: 1, Height: 1}, 40, 60, false},
		{"zero width", SourceCrop{Height: 1}, 40, 60, false},
		{"negative height", SourceCrop{Width: 1, Height: -1}, 40, 60, false},
		{"right edge", SourceCrop{X: 39, Width: 2, Height: 1}, 40, 60, false},
		{"bottom edge", SourceCrop{Y: 59, Width: 1, Height: 2}, 40, 60, false},
		{"overflow x", SourceCrop{X: maxInt, Width: maxInt, Height: 1}, maxInt, 60, false},
		{"overflow y", SourceCrop{Y: maxInt, Width: 1, Height: maxInt}, 40, maxInt, false},
		{"maximum fits", SourceCrop{X: maxInt - 1, Width: 1, Height: 1}, maxInt, 60, true},
		{"invalid canvas", SourceCrop{Width: 1, Height: 1}, -1, 60, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.crop.ValidWithin(tc.width, tc.height); got != tc.want {
				t.Fatalf("ValidWithin(%d,%d) = %v, want %v", tc.width, tc.height, got, tc.want)
			}
		})
	}
}
