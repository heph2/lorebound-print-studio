package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/heph2/lorebound-print-studio/backend/internal/model"
)

type zipMember struct {
	name string
	data []byte
	mode fs.FileMode
}

func testZIP(t *testing.T, members ...zipMember) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, m := range members {
		header := &zip.FileHeader{Name: m.name, Method: zip.Deflate}
		mode := m.mode
		if mode == 0 {
			mode = 0600
		}
		header.SetMode(mode)
		stream, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Write(m.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func testPNG(t *testing.T, value uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 2, 3))
	for y := range 3 {
		for x := range 2 {
			img.SetNRGBA(x, y, color.NRGBA{R: value, G: 30, B: 90, A: 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func dataID(data []byte) string { hash := sha256.Sum256(data); return hex.EncodeToString(hash[:]) }

func testStore(calls *[]string) func(string, []byte) (model.Asset, error) {
	return func(name string, data []byte) (model.Asset, error) {
		*calls = append(*calls, name)
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return model.Asset{}, err
		}
		return model.Asset{ID: dataID(data), Hash: dataID(data), Name: name, Mime: "image/png", Width: config.Width, Height: config.Height, Size: int64(len(data))}, nil
	}
}

func TestImportMixedZIPNaturalOrderAndSideMapping(t *testing.T) {
	art, back, white, varnish := testPNG(t, 1), testPNG(t, 2), testPNG(t, 3), testPNG(t, 4)
	archive := testZIP(t,
		zipMember{name: "card10.front.png", data: art},
		zipMember{name: "card2.back.white.tiff", data: white},
		zipMember{name: "card2.front.varnish.webp", data: varnish},
		zipMember{name: "card2.back.jpg", data: back},
		zipMember{name: "card2.front.white.png", data: white},
		zipMember{name: "card2.back.varnish.png", data: varnish},
		zipMember{name: "card2.front.png", data: art},
		zipMember{name: "notes.txt", data: []byte("not artwork")},
	)
	files := []File{{Name: "mixed.zip", Data: archive}, {Name: "card1.png", Data: art}}
	calls := []string{}
	result, err := Import(context.Background(), files, testStore(&calls))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Cards) != 3 || len(result.Assets) != 4 || len(calls) != 4 {
		t.Fatalf("counts cards/assets/store: %d/%d/%d", len(result.Cards), len(result.Assets), len(calls))
	}
	if got := []string{result.Cards[0].Name, result.Cards[1].Name, result.Cards[2].Name}; !reflect.DeepEqual(got, []string{"card1", "card2", "card10"}) {
		t.Fatalf("natural order %v", got)
	}
	seen := map[string]bool{}
	for _, card := range result.Cards {
		parsed, err := uuid.Parse(card.ID)
		if err != nil || parsed.Version() != 4 || seen[card.ID] {
			t.Fatalf("not a unique v4 UUID: %q", card.ID)
		}
		seen[card.ID] = true
		if card.Quantity != 1 {
			t.Fatalf("default quantity %d", card.Quantity)
		}
	}
	card := result.Cards[1]
	if card.Front.Artwork != dataID(art) || card.Front.White != dataID(white) || card.Front.Varnish != dataID(varnish) || card.Back.Artwork != dataID(back) || card.Back.White != dataID(white) || card.Back.Varnish != dataID(varnish) {
		t.Fatalf("wrong side/layer mapping: %+v", card)
	}
	if card.Front.WhiteMode != "imported" || card.Front.VarnishMode != "imported" || card.Back.WhiteMode != "imported" || card.Back.VarnishMode != "imported" {
		t.Fatalf("mask modes: %+v", card)
	}
	plain := result.Cards[0]
	want := model.DefaultSide()
	want.Artwork = dataID(art)
	if plain.Front != want || plain.Back != model.DefaultSide() {
		t.Fatalf("plain image defaults: %+v", plain)
	}
	if !strings.Contains(strings.Join(result.Warnings, "\n"), "Duplicate") || !strings.Contains(strings.Join(result.Warnings, "\n"), "notes.txt") {
		t.Fatalf("missing warnings: %v", result.Warnings)
	}
	if files[0].Name != "mixed.zip" {
		t.Fatal("caller upload slice reordered")
	}
}

func TestImportManifestPreservesIdentityQuantityAndInheritedBack(t *testing.T) {
	art, mask := testPNG(t, 1), testPNG(t, 2)
	id := "6a7c0354-8061-4f34-996f-e071e6bbc073"
	manifest := fmt.Sprintf(`{"cards":[{"id":%q,"name":"Card 10","quantity":7,"front":{"artwork":"art/front.png","white":"mask.png"},"back":{"varnish":"mask.png"}},{"name":"Card 2","front":{"artwork":"art/front.png"}}]}`, id)
	archive := testZIP(t, zipMember{name: "manifest.json", data: []byte(manifest)}, zipMember{name: "art/", mode: fs.ModeDir | 0700}, zipMember{name: "art/front.png", data: art}, zipMember{name: "mask.png", data: mask}, zipMember{name: "unreferenced.front.white.png", data: []byte("invalid image deliberately not stored")}, zipMember{name: "hidden.exe", data: []byte("not an image")})
	calls := []string{}
	result, err := Import(context.Background(), []File{{Name: "manifest.zip", Data: archive}}, testStore(&calls))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Cards) != 2 || result.Cards[0].Name != "Card 2" {
		t.Fatalf("natural manifest order: %+v", result.Cards)
	}
	card := result.Cards[1]
	if card.ID != id || card.Quantity != 7 || card.Back.Artwork != "" || card.Back.Varnish != dataID(mask) || card.Back.VarnishMode != "imported" {
		t.Fatalf("manifest mapping: %+v", card)
	}
	if len(calls) != 2 || len(result.Warnings) != 2 {
		t.Fatalf("unreferenced files stored or not warned: %v %v", calls, result.Warnings)
	}
}

func TestImportRejectsOutOfBoundsSourceCrop(t *testing.T) {
	art := testPNG(t, 1)
	maxInt := int(^uint(0) >> 1)
	for name, crop := range map[string]string{
		"past right":     `{"x":1,"y":0,"width":2,"height":1}`,
		"past bottom":    `{"x":0,"y":2,"width":1,"height":2}`,
		"origin outside": `{"x":2,"y":0,"width":1,"height":1}`,
		"overflow":       fmt.Sprintf(`{"x":1,"y":0,"width":%d,"height":1}`, maxInt),
	} {
		for _, side := range []string{"front", "back"} {
			t.Run(name+"/"+side, func(t *testing.T) {
				manifest := fmt.Sprintf(`{"cards":[{"name":"Native frame","front":{"artwork":"art.png","source_crop":%s}}]}`, crop)
				if side == "back" {
					manifest = fmt.Sprintf(`{"cards":[{"name":"Native frame","front":{"artwork":"art.png"},"back":{"artwork":"art.png","source_crop":%s}}]}`, crop)
				}
				archive := testZIP(t, zipMember{name: "manifest.json", data: []byte(manifest)}, zipMember{name: "art.png", data: art})
				calls := []string{}
				result, err := Import(context.Background(), []File{{Name: "native-bleed.zip", Data: archive}}, testStore(&calls))
				if err == nil || !strings.Contains(err.Error(), side+".source_crop") || !strings.Contains(err.Error(), "art.png") || !reflect.DeepEqual(result, Result{}) {
					t.Fatalf("invalid crop returned a usable import: %+v %v", result, err)
				}
			})
		}
	}
}

func TestImportSourceCropUsesOrientedArtworkBounds(t *testing.T) {
	art := testPNG(t, 1) // Encoded frame is 2 x 3; store metadata represents its 3 x 2 oriented frame.
	for _, tc := range []struct {
		name  string
		crop  string
		valid bool
	}{
		{"fits oriented only", `{"x":0,"y":0,"width":3,"height":2}`, true},
		{"fits encoded only", `{"x":0,"y":0,"width":2,"height":3}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := fmt.Sprintf(`{"cards":[{"front":{"artwork":"art.png","source_crop":%s}}]}`, tc.crop)
			archive := testZIP(t, zipMember{name: "manifest.json", data: []byte(manifest)}, zipMember{name: "art.png", data: art})
			result, err := Import(context.Background(), []File{{Name: "oriented.zip", Data: archive}}, func(_ string, data []byte) (model.Asset, error) {
				return model.Asset{ID: dataID(data), Width: 3, Height: 2}, nil
			})
			if tc.valid {
				if err != nil || len(result.Cards) != 1 {
					t.Fatalf("oriented crop refused: %+v %v", result, err)
				}
			} else if err == nil || !reflect.DeepEqual(result, Result{}) {
				t.Fatalf("encoded bounds used instead of oriented metadata: %+v %v", result, err)
			}
		})
	}
}

func TestImportDeterministicAcrossUploadAndZIPOrder(t *testing.T) {
	art := testPNG(t, 1)
	a := []zipMember{{name: "x10.front.png", data: art}, {name: "x2.front.png", data: art}, {name: "notes.txt", data: []byte("notes")}}
	b := []zipMember{a[2], a[1], a[0]}
	first := []File{{Name: "z.zip", Data: testZIP(t, a...)}, {Name: "a1.png", Data: art}}
	second := []File{{Name: "a1.png", Data: art}, {Name: "z.zip", Data: testZIP(t, b...)}}
	var previous Result
	for i, files := range [][]File{first, second} {
		calls := []string{}
		result, err := Import(context.Background(), files, testStore(&calls))
		if err != nil {
			t.Fatal(err)
		}
		for j := range result.Cards {
			result.Cards[j].ID = ""
		}
		if i == 1 && !reflect.DeepEqual(previous, result) {
			t.Fatalf("order-dependent result: %+v / %+v", previous, result)
		}
		previous = result
	}
}

func TestImportRejectsAmbiguousAndUnpairedLayersBeforeStorage(t *testing.T) {
	art := testPNG(t, 1)
	cases := map[string][]File{
		"two fronts":                {{Name: "a.front.png", Data: art}, {Name: "a.front.jpg", Data: art}},
		"plain collides with front": {{Name: "a.png", Data: art}, {Name: "a.front.png", Data: art}},
		"front mask only":           {{Name: "a.front.white.png", Data: art}},
		"back mask orphan":          {{Name: "a.front.png", Data: art}, {Name: "a.back.varnish.png", Data: art}},
		"back only":                 {{Name: "a.back.png", Data: art}},
		"repeated upload":           {{Name: "a.png", Data: art}, {Name: "a.png", Data: art}},
		"missing basename":          {{Name: "folder/.front.png", Data: art}},
		"later source invalid":      {{Name: "a.zip", Data: testZIP(t, zipMember{name: "good.png", data: art})}, {Name: "z.zip", Data: testZIP(t, zipMember{name: "broken.front.white.png", data: art})}},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			calls := []string{}
			result, err := Import(context.Background(), files, testStore(&calls))
			if err == nil || len(calls) != 0 || !reflect.DeepEqual(result, Result{}) {
				t.Fatalf("error/result/store: %v %+v %v", err, result, calls)
			}
		})
	}
}

func TestImportRejectsInvalidManifestBeforeStorage(t *testing.T) {
	art := testPNG(t, 1)
	id := "6a7c0354-8061-4f34-996f-e071e6bbc073"
	cases := map[string]string{
		"malformed":               `{"cards":[`,
		"trailing":                `{"cards":[{"front":{"artwork":"a.png"}}]} {}`,
		"unknown field":           `{"cards":[{"front":{"artwork":"a.png"},"quanity":4}]}`,
		"no front":                `{"cards":[{"back":{"artwork":"a.png"}}]}`,
		"missing file":            `{"cards":[{"front":{"artwork":"missing.png"}}]}`,
		"case mismatch":           `{"cards":[{"front":{"artwork":"A.png"}}]}`,
		"traversal":               `{"cards":[{"front":{"artwork":"../a.png"}}]}`,
		"absolute":                `{"cards":[{"front":{"artwork":"/a.png"}}]}`,
		"backslash":               `{"cards":[{"front":{"artwork":"folder\\a.png"}}]}`,
		"URL":                     `{"cards":[{"front":{"artwork":"https://example.test/a.png"}}]}`,
		"unsupported reference":   `{"cards":[{"front":{"artwork":"data.bin"}}]}`,
		"duplicate field":         `{"cards":[{"front":{"artwork":"a.png","artwork":"b.png"}}]}`,
		"escaped duplicate field": `{"cards":[{"front":{"artwork":"a.png","art\u0077ork":"b.png"}}]}`,
		"case duplicate field":    `{"cards":[{"front":{"artwork":"a.png","Artwork":"b.png"}}]}`,
		"zero quantity":           `{"cards":[{"quantity":0,"front":{"artwork":"a.png"}}]}`,
		"negative quantity":       `{"cards":[{"quantity":-1,"front":{"artwork":"a.png"}}]}`,
		"fractional quantity":     `{"cards":[{"quantity":1.5,"front":{"artwork":"a.png"}}]}`,
		"negative crop origin":    `{"cards":[{"front":{"artwork":"a.png","source_crop":{"x":-1,"y":0,"width":1,"height":1}}}]}`,
		"zero crop width":         `{"cards":[{"front":{"artwork":"a.png","source_crop":{"x":0,"y":0,"width":0,"height":1}}}]}`,
		"negative crop height":    `{"cards":[{"front":{"artwork":"a.png","source_crop":{"x":0,"y":0,"width":1,"height":-1}}}]}`,
		"fractional crop":         `{"cards":[{"front":{"artwork":"a.png","source_crop":{"x":0.5,"y":0,"width":1,"height":1}}}]}`,
		"crop without artwork":    `{"cards":[{"front":{"artwork":"a.png"},"back":{"white":"a.png","source_crop":{"x":0,"y":0,"width":1,"height":1}}}]}`,
		"bad UUID":                `{"cards":[{"id":"not-a-uuid","front":{"artwork":"a.png"}}]}`,
		"zero UUID":               `{"cards":[{"id":"00000000-0000-0000-0000-000000000000","front":{"artwork":"a.png"}}]}`,
		"duplicate UUID":          fmt.Sprintf(`{"cards":[{"id":%q,"front":{"artwork":"a.png"}},{"id":%q,"front":{"artwork":"a.png"}}]}`, id, id),
		"empty cards":             `{"cards":[]}`,
		"null":                    `null`,
	}
	for name, manifest := range cases {
		t.Run(name, func(t *testing.T) {
			archive := testZIP(t, zipMember{name: "manifest.json", data: []byte(manifest)}, zipMember{name: "a.png", data: art}, zipMember{name: "data.bin", data: art})
			calls := []string{}
			result, err := Import(context.Background(), []File{{Name: "cards.zip", Data: archive}}, testStore(&calls))
			if err == nil || len(calls) != 0 || !reflect.DeepEqual(result, Result{}) {
				t.Fatalf("error/result/store: %v %+v %v", err, result, calls)
			}
			if !strings.Contains(err.Error(), "cards.zip") {
				t.Fatalf("missing actionable archive name: %v", err)
			}
		})
	}
}

func TestImportDoesNotDecodeUnknownExtensions(t *testing.T) {
	art := testPNG(t, 1)
	calls := []string{}
	result, err := Import(context.Background(), []File{{Name: "a.png", Data: art}, {Name: "image.bin", Data: art}, {Name: "readme.txt", Data: []byte("invalid raster")}}, testStore(&calls))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"a.png"}) || len(result.Cards) != 1 || len(result.Warnings) != 2 {
		t.Fatalf("unknown extensions decoded: %v %+v", calls, result)
	}
}

func TestImportCancellationAndStoreFailureReturnNoPartialResult(t *testing.T) {
	art := testPNG(t, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := []string{}
	result, err := Import(ctx, []File{{Name: "a.png", Data: art}}, testStore(&calls))
	if !errors.Is(err, context.Canceled) || len(calls) != 0 || !reflect.DeepEqual(result, Result{}) {
		t.Fatalf("precanceled import: %+v %v %v", result, err, calls)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	result, err = Import(ctx, []File{{Name: "a.png", Data: art}}, func(name string, data []byte) (model.Asset, error) {
		cancel()
		return model.Asset{ID: "id", Width: 1, Height: 1}, nil
	})
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(result, Result{}) {
		t.Fatalf("cancellation while storing: %+v %v", result, err)
	}
	storeErr := errors.New("decoder rejected pixel bomb")
	result, err = Import(context.Background(), []File{{Name: "a.png", Data: art}, {Name: "b.png", Data: testPNG(t, 2)}}, func(name string, data []byte) (model.Asset, error) {
		if name == "b.png" {
			return model.Asset{}, storeErr
		}
		return model.Asset{ID: dataID(data), Width: 1, Height: 1}, nil
	})
	if !errors.Is(err, storeErr) || !strings.Contains(err.Error(), "b.png") || !reflect.DeepEqual(result, Result{}) {
		t.Fatalf("store failure: %+v %v", result, err)
	}
}

func TestImportPixelLimitAndInvalidMetadata(t *testing.T) {
	for _, size := range [][2]int{{0, 1}, {1, 0}, {-1, 2}, {50_000_001, 1}, {10_000, 5_001}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			result, err := Import(context.Background(), []File{{Name: "large.png", Data: []byte("store validates real metadata")}}, func(string, []byte) (model.Asset, error) {
				return model.Asset{ID: "id", Width: size[0], Height: size[1]}, nil
			})
			if err == nil || !strings.Contains(err.Error(), "large.png") || !reflect.DeepEqual(result, Result{}) {
				t.Fatalf("invalid dimensions accepted: %+v %v", result, err)
			}
		})
	}
	result, err := Import(context.Background(), []File{{Name: "edge.png", Data: []byte("metadata")}}, func(string, []byte) (model.Asset, error) {
		return model.Asset{ID: "id", Width: 10_000, Height: 5_000}, nil
	})
	if err != nil || len(result.Cards) != 1 {
		t.Fatalf("exact pixel limit rejected: %+v %v", result, err)
	}
}

func TestNaturalSortArbitraryDigitRuns(t *testing.T) {
	pairs := [][2]string{{"card2", "card10"}, {"card9", "card999999999999999999999999999999999999"}, {"card1", "card01"}, {"card01", "card001"}, {"Card2", "card2"}, {"A2a", "a2b"}, {"card", "card0"}, {"card0", "card00"}}
	for _, pair := range pairs {
		if !naturalLess(pair[0], pair[1]) || naturalLess(pair[1], pair[0]) || naturalLess(pair[0], pair[0]) {
			t.Fatalf("bad natural comparison %q/%q", pair[0], pair[1])
		}
	}
}
