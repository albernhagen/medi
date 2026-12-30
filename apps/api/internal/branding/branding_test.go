package branding_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"medi/internal/branding"
	"medi/internal/branding/brandingtest"
)

func TestDetect_GivenAPNGOrAnSVG_ThenItsType(t *testing.T) {
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"png":                              {brandingtest.PlaceholderPNG, branding.TypePNG},
		"bare svg":                         {brandingtest.PlaceholderSVG, branding.TypeSVG},
		"svg with a declaration":           {[]byte("\xef\xbb\xbf<?xml version=\"1.0\"?>\n<!-- a note -->\n<!DOCTYPE svg>\n<svg>\n</svg>"), branding.TypeSVG},
		"svg with entities in its doctype": {[]byte("<!DOCTYPE svg PUBLIC \"x\" \"y\" [\n<!ENTITY a \"b\">\n]>\n<svg/>"), branding.TypeSVG},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := branding.Detect(tc.data)
			if err != nil || got != tc.want {
				t.Errorf("Detect = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestDetect_GivenAnythingElse_ThenErrNotImage(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty":                       nil,
		"doctype subset left open":    []byte("<!DOCTYPE svg [<!ENTITY a \"b\"><svg/>"),
		"html after a doctype subset": []byte("<!DOCTYPE svg [<!ENTITY a \"b\">]><html/>"),
		"html":                        []byte("<html><svg></svg></html>"),
		"svg-like element":            []byte("<svgx></svgx>"),
		"jpeg":                        {0xff, 0xd8, 0xff, 0xe0},
		"gif":                         []byte("GIF89a"),
		"unclosed comment":            []byte("<!-- <svg>"),
		"not utf-8":                   []byte("<svg>\xff</svg>"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := branding.Detect(data); !errors.Is(err, branding.ErrNotImage) {
				t.Errorf("Detect err = %v, want ErrNotImage", err)
			}
		})
	}
}

func TestDetect_GivenAFileOverTheCap_ThenErrTooLarge(t *testing.T) {
	data := append(bytes.Clone(brandingtest.PlaceholderPNG), make([]byte, branding.MaxArtworkBytes)...)
	if _, err := branding.Detect(data); !errors.Is(err, branding.ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
	atCap := append(bytes.Clone(brandingtest.PlaceholderPNG), make([]byte, branding.MaxArtworkBytes-len(brandingtest.PlaceholderPNG))...)
	if _, err := branding.Detect(atCap); err != nil {
		t.Errorf("a file at the cap: err = %v", err)
	}
}

func TestSettings_GivenANewAccount_ThenOffAndUnavailable(t *testing.T) {
	svc := branding.NewService(brandingtest.New(), brandingtest.New())
	got, err := svc.Settings(context.Background(), "new")
	if err != nil || got != (branding.Settings{}) {
		t.Errorf("Settings = %+v, %v; want off and unavailable", got, err)
	}
}

func TestSetFullLogo_ThenStoredForThatAccountOnly(t *testing.T) {
	store := brandingtest.New().WithArtwork(branding.Artwork{ContentType: branding.TypePNG, Data: brandingtest.PlaceholderPNG})
	svc := branding.NewService(store, store)
	ctx := context.Background()
	got, err := svc.SetFullLogo(ctx, "a", true)
	if err != nil || got != (branding.Settings{FullLogo: true, Available: true}) {
		t.Fatalf("SetFullLogo = %+v, %v", got, err)
	}
	if other, _ := svc.Settings(ctx, "b"); other.FullLogo {
		t.Error("another account's switch turned on")
	}
	if got, _ := svc.SetFullLogo(ctx, "a", false); got.FullLogo {
		t.Error("switch still on after turning it off")
	}
}

func TestUpload_GivenARefusedFile_ThenTheStoredOneStays(t *testing.T) {
	old := branding.Artwork{ContentType: branding.TypeSVG, Data: brandingtest.PlaceholderSVG}
	store := brandingtest.New().WithArtwork(old)
	svc := branding.NewService(store, store)
	if _, err := svc.Upload(context.Background(), []byte("GIF89a")); !errors.Is(err, branding.ErrNotImage) {
		t.Fatalf("err = %v, want ErrNotImage", err)
	}
	got, _ := store.Artwork(context.Background())
	if store.Puts != 0 || !bytes.Equal(got.Data, old.Data) {
		t.Error("the stored file changed")
	}
}

func TestUpload_GivenAPNG_ThenStoredWithItsType(t *testing.T) {
	store := brandingtest.New()
	svc := branding.NewService(store, store)
	if _, err := svc.Upload(context.Background(), brandingtest.PlaceholderPNG); err != nil {
		t.Fatal(err)
	}
	got, err := store.Artwork(context.Background())
	if err != nil || got.ContentType != branding.TypePNG || !bytes.Equal(got.Data, brandingtest.PlaceholderPNG) {
		t.Errorf("stored %+v, %v", got, err)
	}
}

func TestArtworkFor_GivenTheSwitchOff_ThenErrSwitchOff(t *testing.T) {
	store := brandingtest.New().WithArtwork(branding.Artwork{ContentType: branding.TypePNG, Data: brandingtest.PlaceholderPNG})
	svc := branding.NewService(store, store)
	ctx := context.Background()
	if _, err := svc.ArtworkFor(ctx, "a"); !errors.Is(err, branding.ErrSwitchOff) {
		t.Errorf("off: err = %v, want ErrSwitchOff", err)
	}
	_ = store.SetFullLogo(ctx, "a", true)
	if got, err := svc.ArtworkFor(ctx, "a"); err != nil || got.ContentType != branding.TypePNG {
		t.Errorf("on: %+v, %v", got, err)
	}
}

func TestArtworkFor_GivenNoArtwork_ThenErrNoArtwork(t *testing.T) {
	store := brandingtest.New()
	_ = store.SetFullLogo(context.Background(), "a", true)
	svc := branding.NewService(store, store)
	if _, err := svc.ArtworkFor(context.Background(), "a"); !errors.Is(err, branding.ErrNoArtwork) {
		t.Errorf("err = %v, want ErrNoArtwork", err)
	}
}

func TestService_GivenAStoreError_ThenItIsReturned(t *testing.T) {
	store := brandingtest.New()
	store.Err = errors.New("down")
	svc := branding.NewService(store, store)
	if _, err := svc.Settings(context.Background(), "a"); err == nil {
		t.Error("Settings: no error")
	}
	if _, err := svc.Upload(context.Background(), brandingtest.PlaceholderPNG); err == nil {
		t.Error("Upload: no error")
	}
}
