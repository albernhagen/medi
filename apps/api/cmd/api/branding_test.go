package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medi/internal/auth/authtest"
	"medi/internal/branding"
	"medi/internal/branding/brandingtest"
)

// newBrandingTestApp signs in owner@example.com and friend@example.com; the owner setting names
// owner@example.com. Every image is a placeholder, never the real artwork.
func newBrandingTestApp(t *testing.T, store *brandingtest.Store) *App {
	t.Helper()
	app := newMeTestAppWithInvites(t, authtest.Keys{}, authtest.NewInvites("owner@example.com", "friend@example.com"))
	app.ownerEmail = "owner@example.com"
	app.brandingService = branding.NewService(store, store)
	return app
}

// callAsAccount is callAs with the account's own user ID: callAs gives every email uid-1.
func callAsAccount(app *App, email, uid, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+authtest.Signed(claims(email, func(c map[string]any) { c["sub"] = uid })))
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, req)
	return w
}

func uploadBody(data []byte) string {
	return `{"data":"` + base64.StdEncoding.EncodeToString(data) + `"}`
}

func logoSettingsOf(t *testing.T, body []byte) LogoSettingsResponse {
	t.Helper()
	var got LogoSettingsResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestLogoSettings_GivenANewAccount_ThenOffAndUnavailable(t *testing.T) {
	app := newBrandingTestApp(t, brandingtest.New())
	w := callAs(app, "friend@example.com", http.MethodGet, "/me/logo", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if got := logoSettingsOf(t, w.Body.Bytes()); got.FullLogo || got.Available {
		t.Errorf("settings = %+v, want off and unavailable", got)
	}
}

func TestLogoSettings_GivenTheSwitchTurnedOn_ThenLaterReadsSeeIt(t *testing.T) {
	store := brandingtest.New().WithArtwork(branding.Artwork{ContentType: branding.TypePNG, Data: brandingtest.PlaceholderPNG})
	app := newBrandingTestApp(t, store)
	w := callAs(app, "friend@example.com", http.MethodPut, "/me/logo", `{"fullLogo":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT status = %d", w.Code)
	}
	if got := logoSettingsOf(t, callAs(app, "friend@example.com", http.MethodGet, "/me/logo", "").Body.Bytes()); !got.FullLogo || !got.Available {
		t.Errorf("after on: %+v", got)
	}
	if got := logoSettingsOf(t, callAsAccount(app, "owner@example.com", "uid-owner", http.MethodGet, "/me/logo", "").Body.Bytes()); got.FullLogo {
		t.Error("another account's switch turned on")
	}
	callAs(app, "friend@example.com", http.MethodPut, "/me/logo", `{"fullLogo":false}`)
	if got := logoSettingsOf(t, callAs(app, "friend@example.com", http.MethodGet, "/me/logo", "").Body.Bytes()); got.FullLogo {
		t.Error("still on after turning it off")
	}
}

func TestLogoSettings_GivenABadBody_Then400(t *testing.T) {
	app := newBrandingTestApp(t, brandingtest.New())
	for _, body := range []string{"", "{}", `{"fullLogo":"yes"}`, "[true]"} {
		if w := callAs(app, "friend@example.com", http.MethodPut, "/me/logo", body); w.Code != http.StatusBadRequest {
			t.Errorf("body %q: status = %d, want 400", body, w.Code)
		}
	}
}

func TestUploadFullLogo_GivenAnyoneButTheOwner_Then403AndTheFileStays(t *testing.T) {
	old := branding.Artwork{ContentType: branding.TypeSVG, Data: brandingtest.PlaceholderSVG}
	for name, owner := range map[string]string{"another account": "owner@example.com", "no owner setting": ""} {
		t.Run(name, func(t *testing.T) {
			store := brandingtest.New().WithArtwork(old)
			app := newBrandingTestApp(t, store)
			app.ownerEmail = owner
			caller := "friend@example.com"
			if owner == "" {
				caller = "owner@example.com"
			}
			w := callAs(app, caller, http.MethodPut, "/logo/full", uploadBody(brandingtest.PlaceholderPNG))
			if w.Code != http.StatusForbidden || errorCodeOf(w) != "not_owner" {
				t.Errorf("status = %d %q, want 403 not_owner", w.Code, errorCodeOf(w))
			}
			got, _ := store.Artwork(context.Background())
			if store.Puts != 0 || !bytes.Equal(got.Data, old.Data) {
				t.Error("the stored file changed")
			}
		})
	}
}

func TestUploadFullLogo_GivenTheOwnerAndAPNGOrSVG_ThenStored(t *testing.T) {
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"png": {brandingtest.PlaceholderPNG, branding.TypePNG},
		"svg": {brandingtest.PlaceholderSVG, branding.TypeSVG},
	} {
		t.Run(name, func(t *testing.T) {
			store := brandingtest.New()
			app := newBrandingTestApp(t, store)
			w := callAs(app, "owner@example.com", http.MethodPut, "/logo/full", uploadBody(tc.data))
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("status = %d %s", w.Code, w.Body)
			}
			got, _ := store.Artwork(context.Background())
			if got.ContentType != tc.want || !bytes.Equal(got.Data, tc.data) {
				t.Errorf("stored %+v", got)
			}
		})
	}
}

func TestUploadFullLogo_GivenNotAnImageOrTooLarge_Then400AndTheFileStays(t *testing.T) {
	tooLarge := append(bytes.Clone(brandingtest.PlaceholderPNG), make([]byte, branding.MaxArtworkBytes)...)
	wayTooLarge := `{"data":"` + strings.Repeat("A", maxLogoBodyBytes) + `"}`
	for name, tc := range map[string]struct{ body, code string }{
		"a gif":                   {uploadBody([]byte("GIF89a")), "not_image"},
		"html":                    {uploadBody([]byte("<html><script>alert(1)</script></html>")), "not_image"},
		"just over the cap":       {uploadBody(tooLarge), "too_large"},
		"a body over the cap":     {wayTooLarge, "too_large"},
		"not base64":              {`{"data":"!!"}`, errorCodeInvalidRequest},
		"no JSON":                 {"png", errorCodeInvalidRequest},
		"an empty file":           {`{"data":""}`, "not_image"},
		"a missing data property": {`{}`, "not_image"},
	} {
		t.Run(name, func(t *testing.T) {
			old := branding.Artwork{ContentType: branding.TypeSVG, Data: brandingtest.PlaceholderSVG}
			store := brandingtest.New().WithArtwork(old)
			app := newBrandingTestApp(t, store)
			w := callAs(app, "owner@example.com", http.MethodPut, "/logo/full", tc.body)
			if w.Code != http.StatusBadRequest || errorCodeOf(w) != tc.code {
				t.Errorf("status = %d %q, want 400 %q", w.Code, errorCodeOf(w), tc.code)
			}
			got, _ := store.Artwork(context.Background())
			if store.Puts != 0 || !bytes.Equal(got.Data, old.Data) {
				t.Error("the stored file changed")
			}
		})
	}
}

func TestGetFullLogo_GivenTheSwitchOn_ThenTheFileWithNosniffAndCSP(t *testing.T) {
	store := brandingtest.New().WithArtwork(branding.Artwork{ContentType: branding.TypeSVG, Data: brandingtest.PlaceholderSVG})
	_ = store.SetFullLogo(context.Background(), "uid-1", true)
	app := newBrandingTestApp(t, store)
	w := callAs(app, "friend@example.com", http.MethodGet, "/logo/full", "")
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), brandingtest.PlaceholderSVG) {
		t.Fatalf("status = %d", w.Code)
	}
	for header, want := range map[string]string{
		"Content-Type":            branding.TypeSVG,
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox",
		"Cache-Control":           "no-store",
	} {
		if got := w.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestGetFullLogo_GivenTheSwitchOffOrNoFile_ThenRefusedWithNoFile(t *testing.T) {
	withFile := brandingtest.New().WithArtwork(branding.Artwork{ContentType: branding.TypePNG, Data: brandingtest.PlaceholderPNG})
	app := newBrandingTestApp(t, withFile)
	w := callAs(app, "friend@example.com", http.MethodGet, "/logo/full", "")
	if w.Code != http.StatusForbidden || errorCodeOf(w) != "full_logo_off" {
		t.Errorf("switch off: status = %d %q", w.Code, errorCodeOf(w))
	}
	if bytes.Contains(w.Body.Bytes(), []byte("PNG")) {
		t.Error("the file was sent to an account whose switch is off")
	}

	noFile := brandingtest.New()
	_ = noFile.SetFullLogo(context.Background(), "uid-1", true)
	app = newBrandingTestApp(t, noFile)
	if w := callAs(app, "friend@example.com", http.MethodGet, "/logo/full", ""); w.Code != http.StatusNotFound || errorCodeOf(w) != "no_full_logo" {
		t.Errorf("no file: status = %d %q", w.Code, errorCodeOf(w))
	}
}

func TestBranding_GivenTheStoreDown_Then503(t *testing.T) {
	store := brandingtest.New()
	store.Err = errors.New("down")
	app := newBrandingTestApp(t, store)
	if w := callAs(app, "friend@example.com", http.MethodGet, "/me/logo", ""); w.Code != http.StatusServiceUnavailable || errorCodeOf(w) != "branding_unavailable" {
		t.Errorf("status = %d %q", w.Code, errorCodeOf(w))
	}
}
