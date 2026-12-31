package config

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
)

func TestLoad(t *testing.T) {
	t.Run("reads MEDI_APP_USERAGENT", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.App.UserAgent != "medi (https://example.org/contact)" {
			t.Errorf("UserAgent = %q", cfg.App.UserAgent)
		}
	})
	t.Run("reads MEDI_PUSH_PRIVATEKEY with its line breaks, empty by default", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Push.PrivateKey != "" {
			t.Error("a push key is set by default")
		}
		viper.Reset()
		t.Setenv("MEDI_PUSH_PRIVATEKEY", "line one\nline two\n")
		if cfg, err = Load(); err != nil {
			t.Fatal(err)
		}
		if cfg.Push.PrivateKey != "line one\nline two\n" {
			t.Errorf("PrivateKey = %q", cfg.Push.PrivateKey)
		}
	})
	t.Run("rate limit defaults to 120 a minute, reads MEDI_RATELIMIT_PERMINUTE and refuses 0", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.RateLimit.PerMinute != 120 {
			t.Errorf("PerMinute = %d, want 120", cfg.RateLimit.PerMinute)
		}
		viper.Reset()
		t.Setenv("MEDI_RATELIMIT_PERMINUTE", "10")
		if cfg, err = Load(); err != nil {
			t.Fatal(err)
		}
		if cfg.RateLimit.PerMinute != 10 {
			t.Errorf("PerMinute = %d, want 10", cfg.RateLimit.PerMinute)
		}
		viper.Reset()
		t.Setenv("MEDI_RATELIMIT_PERMINUTE", "0")
		if _, err = Load(); err == nil {
			t.Error("0 requests a minute was accepted")
		}
	})
	t.Run("rate limit instances default to 1, read MEDI_RATELIMIT_MAXINSTANCES and refuse 0 or more than the limit", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		// The default matches prod's one API instance, so a user keeps the whole limit.
		if cfg.RateLimit.MaxInstances != 1 {
			t.Errorf("MaxInstances = %d, want 1", cfg.RateLimit.MaxInstances)
		}
		viper.Reset()
		t.Setenv("MEDI_RATELIMIT_MAXINSTANCES", "3")
		if cfg, err = Load(); err != nil {
			t.Fatal(err)
		}
		if cfg.RateLimit.MaxInstances != 3 {
			t.Errorf("MaxInstances = %d, want 3", cfg.RateLimit.MaxInstances)
		}
		viper.Reset()
		t.Setenv("MEDI_RATELIMIT_MAXINSTANCES", "0")
		if _, err = Load(); err == nil {
			t.Error("0 instances was accepted")
		}
		viper.Reset()
		t.Setenv("MEDI_RATELIMIT_MAXINSTANCES", "101")
		if _, err = Load(); err == nil {
			t.Error("101 instances was accepted")
		}
		viper.Reset()
		t.Setenv("MEDI_RATELIMIT_MAXINSTANCES", "3")
		t.Setenv("MEDI_RATELIMIT_PERMINUTE", "2")
		if _, err = Load(); err == nil {
			t.Error("a limit of 2 over 3 instances was accepted")
		}
	})
	t.Run("Gemini and YouTube default to off, read their settings and refuse a bad model or key", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Gemini.APIKey != "" || cfg.YouTube.APIKey != "" || cfg.Gemini.Model != "gemini-3.8-flash" {
			t.Errorf("defaults = %+v, %+v", cfg.Gemini, cfg.YouTube)
		}
		viper.Reset()
		t.Setenv("MEDI_GEMINI_APIKEY", "test-gemini")
		t.Setenv("MEDI_GEMINI_MODEL", "gemini-3.5-flash-lite")
		t.Setenv("MEDI_YOUTUBE_APIKEY", "test-youtube")
		if cfg, err = Load(); err != nil {
			t.Fatal(err)
		}
		if cfg.Gemini.APIKey != "test-gemini" || cfg.Gemini.Model != "gemini-3.5-flash-lite" || cfg.YouTube.APIKey != "test-youtube" {
			t.Errorf("read = %+v, %+v", cfg.Gemini, cfg.YouTube)
		}
		for name, value := range map[string]string{
			"MEDI_GEMINI_MODEL":   "../models/x?key=y",
			"MEDI_GEMINI_APIKEY":  "two words",
			"MEDI_YOUTUBE_APIKEY": "line\nbreak",
		} {
			viper.Reset()
			t.Setenv(name, value)
			_, err := Load()
			if err == nil {
				t.Errorf("%s = %q was accepted", name, value)
			} else if strings.Contains(err.Error(), value) {
				t.Errorf("the error prints the value: %v", err)
			}
			t.Setenv("MEDI_GEMINI_MODEL", "gemini-3.5-flash-lite")
			t.Setenv("MEDI_GEMINI_APIKEY", "test-gemini")
			t.Setenv("MEDI_YOUTUBE_APIKEY", "test-youtube")
		}
	})
	t.Run("CAIC owner defaults to nobody and reads MEDI_CAIC_OWNEREMAIL", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.CAIC.OwnerEmail != "" {
			t.Errorf("OwnerEmail = %q, want no default", cfg.CAIC.OwnerEmail)
		}
		viper.Reset()
		t.Setenv("MEDI_CAIC_OWNEREMAIL", "owner@example.com")
		if cfg, err = Load(); err != nil {
			t.Fatal(err)
		}
		if cfg.CAIC.OwnerEmail != "owner@example.com" {
			t.Errorf("OwnerEmail = %q", cfg.CAIC.OwnerEmail)
		}
	})
	t.Run("CAIC accounts are split on commas and normalised", func(t *testing.T) {
		got := CAICConfig{OwnerEmail: " Owner@Example.com ,, friend@example.com, "}.Readers()
		if !slices.Equal(got, []string{"owner@example.com", "friend@example.com"}) {
			t.Errorf("Readers = %q", got)
		}
	})
	t.Run("a single comma names no CAIC account, as docs/runbooks/delete-caic-discussions.md relies on", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		t.Setenv("MEDI_CAIC_OWNEREMAIL", ",")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.CAIC.Readers(); len(got) != 0 {
			t.Errorf("Readers = %q, want nobody", got)
		}
	})
	t.Run("CAIC accounts that are not up to 3 emails are refused without printing them", func(t *testing.T) {
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		for _, value := range []string{"not-an-address", "a@example.com,not-an-address", "a@example.com b@example.com",
			"a@example.com;b@example.com", "a@example.com,b@example.com,c@example.com,d@example.com"} {
			viper.Reset()
			t.Setenv("MEDI_CAIC_OWNEREMAIL", value)
			_, err := Load()
			if err == nil || strings.Contains(err.Error(), "example.com") || strings.Contains(err.Error(), "not-an-address") {
				t.Errorf("%q: err = %v, want a refusal that leaves the value out", value, err)
			}
		}
	})
	t.Run("invites default to no owner and read the shared mail settings", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Invites != (InvitesConfig{}) {
			t.Errorf("Invites = %+v, want no defaults", cfg.Invites)
		}
		viper.Reset()
		t.Setenv("MEDI_OWNEREMAIL", "owner@example.com")
		t.Setenv("MEDI_RESEND_APIKEY", "re_key")
		t.Setenv("MEDI_DIGEST_FROM", "Medi <digest@example.com>")
		t.Setenv("MEDI_PUBLIC_URL", "https://medi.example")
		if cfg, err = Load(); err != nil {
			t.Fatal(err)
		}
		want := InvitesConfig{OwnerEmail: "owner@example.com", ResendAPIKey: "re_key", From: "Medi <digest@example.com>", PublicURL: "https://medi.example"}
		if cfg.Invites != want {
			t.Errorf("Invites = %+v, want %+v", cfg.Invites, want)
		}
		viper.Reset()
		t.Setenv("MEDI_SMTP_ADDR", "mailpit:1025")
		if _, err = Load(); err == nil {
			t.Error("a test mailbox was accepted outside a local API")
		}
		t.Setenv("MEDI_SMTP_ADDR", "")
		for _, value := range []string{"secret-owner", "a@example.com,b@example.com"} {
			viper.Reset()
			t.Setenv("MEDI_OWNEREMAIL", value)
			if _, err = Load(); err == nil || strings.Contains(err.Error(), "secret-owner") || strings.Contains(err.Error(), "@") {
				t.Errorf("%q: err = %v, want a refusal that leaves the value out", value, err)
			}
		}
	})
	t.Run("MEDI_AVALANCHE_SAMPLES is off by default and only for a local demo- project", func(t *testing.T) {
		for _, tc := range []struct {
			value, environment, project string
			want, refused               bool
		}{
			{"", "", "medi-prod", false, false},
			{"true", "local", "demo-medi", true, false},
			{"true", "", "demo-medi", false, true},
			{"true", "local", "medi-prod", false, true},
		} {
			viper.Reset()
			t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
			t.Setenv("MEDI_AVALANCHE_SAMPLES", tc.value)
			t.Setenv("MEDI_APP_ENVIRONMENT", tc.environment)
			t.Setenv("MEDI_AUTH_PROJECTID", tc.project)
			cfg, err := Load()
			if refused := err != nil && strings.Contains(err.Error(), "MEDI_AVALANCHE_SAMPLES"); refused != tc.refused {
				t.Errorf("%+v: err = %v", tc, err)
			}
			if err == nil && cfg.Avalanche.Samples != tc.want {
				t.Errorf("%+v: samples = %v", tc, cfg.Avalanche.Samples)
			}
		}
	})
	t.Run("Claude summarizer defaults to no key and claude-haiku-5-5", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Anthropic.APIKey != "" || cfg.Anthropic.Model != "claude-haiku-5-5" {
			t.Errorf("Anthropic model = %q, key set = %v; want claude-haiku-5-5 and no key", cfg.Anthropic.Model, cfg.Anthropic.APIKey != "")
		}
	})
	t.Run("reads MEDI_ANTHROPIC_APIKEY and MEDI_ANTHROPIC_MODEL", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		t.Setenv("MEDI_ANTHROPIC_APIKEY", "test-key")
		t.Setenv("MEDI_ANTHROPIC_MODEL", "claude-sonnet-5-5")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Anthropic.APIKey != "test-key" || cfg.Anthropic.Model != "claude-sonnet-5-5" {
			t.Errorf("Anthropic model = %q, key read = %v", cfg.Anthropic.Model, cfg.Anthropic.APIKey == "test-key")
		}
	})
	t.Run("Claude daily cap defaults to 40 and reads MEDI_ANTHROPIC_DAILYCAP", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Anthropic.DailyCap != 40 {
			t.Errorf("DailyCap = %d, want 40", cfg.Anthropic.DailyCap)
		}
		viper.Reset()
		t.Setenv("MEDI_ANTHROPIC_DAILYCAP", "12")
		if cfg, err = Load(); err != nil {
			t.Fatal(err)
		}
		if cfg.Anthropic.DailyCap != 12 {
			t.Errorf("DailyCap = %d, want 12", cfg.Anthropic.DailyCap)
		}
	})
	t.Run("MEDI_ANTHROPIC_DAILYCAP outside 1 to 40 is refused", func(t *testing.T) {
		for _, v := range []string{"0", "-1", "41"} {
			viper.Reset()
			t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
			t.Setenv("MEDI_ANTHROPIC_DAILYCAP", v)
			if _, err := Load(); err == nil {
				t.Errorf("%s: err = nil, want a refusal", v)
			}
		}
	})
	t.Run("blank MEDI_ANTHROPIC_MODEL is refused", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		t.Setenv("MEDI_ANTHROPIC_MODEL", " ")
		if _, err := Load(); err == nil {
			t.Fatal("err = nil, want a refusal")
		}
	})
	t.Run("Open-Meteo cap and cache times default to 8000, 3h, 6h and 12h", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		om := cfg.OpenMeteo
		if om.DailyCap != 8000 || om.CacheTTL != 3*time.Hour || om.EnsembleCacheTTL != 6*time.Hour || om.StaleTTL != 12*time.Hour {
			t.Errorf("OpenMeteo = %+v, want cap 8000, 3h, 6h and 12h", om)
		}
	})
	t.Run("reads MEDI_OPENMETEO_DAILYCAP and the cache times", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		t.Setenv("MEDI_OPENMETEO_DAILYCAP", "500")
		t.Setenv("MEDI_OPENMETEO_CACHETTL", "30m")
		t.Setenv("MEDI_OPENMETEO_ENSEMBLECACHETTL", "2h")
		t.Setenv("MEDI_OPENMETEO_STALETTL", "4h")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		om := cfg.OpenMeteo
		if om.DailyCap != 500 || om.CacheTTL != 30*time.Minute || om.EnsembleCacheTTL != 2*time.Hour || om.StaleTTL != 4*time.Hour {
			t.Errorf("OpenMeteo = %+v, want cap 500, 30m, 2h and 4h", om)
		}
	})
	for name, tc := range map[string]struct{ key, val string }{
		"cap is 0":                           {"MEDI_OPENMETEO_DAILYCAP", "0"},
		"cap passes the tier":                {"MEDI_OPENMETEO_DAILYCAP", "10001"},
		"cache time is 0":                    {"MEDI_OPENMETEO_CACHETTL", "0s"},
		"ensemble cache time is 0":           {"MEDI_OPENMETEO_ENSEMBLECACHETTL", "0s"},
		"stale time is under the ensemble's": {"MEDI_OPENMETEO_STALETTL", "5h"},
	} {
		t.Run("fails when "+name, func(t *testing.T) {
			viper.Reset()
			t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
			t.Setenv(tc.key, tc.val)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Errorf("err = %v, want one naming %s", err, tc.key)
			}
		})
	}
	for name, val := range map[string]string{"empty": "", "blank": "   "} {
		t.Run("fails when "+name, func(t *testing.T) {
			viper.Reset()
			t.Setenv("MEDI_APP_USERAGENT", val)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), "MEDI_APP_USERAGENT") {
				t.Errorf("err = %v, want one naming MEDI_APP_USERAGENT", err)
			}
		})
	}
}

func TestLoadAuth(t *testing.T) {
	base := func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		t.Setenv("K_SERVICE", "")
	}
	t.Run("defaults to the demo-medi project and no emulators", func(t *testing.T) {
		base(t)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.ProjectID != "demo-medi" || cfg.Auth.EmulatorHost != "" || cfg.Firestore.EmulatorHost != "" {
			t.Errorf("Auth = %+v, Firestore = %+v", cfg.Auth, cfg.Firestore)
		}
	})
	t.Run("refuses any other emulator variable outside local mode, naming it", func(t *testing.T) {
		base(t)
		t.Setenv("PUBSUB_EMULATOR_HOST", "localhost:8085")
		t.Setenv("MEDI_APP_ENVIRONMENT", "production")
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "PUBSUB_EMULATOR_HOST") {
			t.Errorf("err = %v, want one naming PUBSUB_EMULATOR_HOST", err)
		}
	})
	t.Run("starts with another emulator variable locally", func(t *testing.T) {
		base(t)
		t.Setenv("PUBSUB_EMULATOR_HOST", "localhost:8085")
		t.Setenv("MEDI_APP_ENVIRONMENT", "local")
		if _, err := Load(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("ignores an empty emulator variable outside local mode", func(t *testing.T) {
		if err := refuseEmulatorVars([]string{"PUBSUB_EMULATOR_HOST=", "PATH=/bin"}); err != nil {
			t.Errorf("err = %v, want nil", err)
		}
	})
	t.Run("starts with both emulators locally", func(t *testing.T) {
		base(t)
		t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "firebase-emulators:9099")
		t.Setenv("FIRESTORE_EMULATOR_HOST", "firebase-emulators:8081")
		t.Setenv("MEDI_APP_ENVIRONMENT", "local")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Firestore.EmulatorHost != "firebase-emulators:8081" || cfg.Auth.EmulatorHost != "firebase-emulators:9099" || !cfg.IsLocal() {
			t.Errorf("cfg = %+v", cfg)
		}
	})
	for name, env := range map[string]map[string]string{
		"the emulator is set and the environment is unset":                {"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099"},
		"the emulator is set and the environment is production":           {"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099", "MEDI_APP_ENVIRONMENT": "production"},
		"the emulator is set on Cloud Run":                                {"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099", "MEDI_APP_ENVIRONMENT": "local", "K_SERVICE": "api"},
		"the Firestore emulator is set and the environment is unset":      {"FIRESTORE_EMULATOR_HOST": "localhost:8081"},
		"the Firestore emulator is set and the environment is production": {"FIRESTORE_EMULATOR_HOST": "localhost:8081", "MEDI_APP_ENVIRONMENT": "production"},
		"the Firestore emulator is set on Cloud Run":                      {"FIRESTORE_EMULATOR_HOST": "localhost:8081", "MEDI_APP_ENVIRONMENT": "local", "K_SERVICE": "api"},
	} {
		t.Run("refuses to start when "+name, func(t *testing.T) {
			base(t)
			for k, v := range env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), "not running locally") {
				t.Errorf("err = %v, want a refusal to accept emulator tokens", err)
			}
		})
	}
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"the emulator is set for a real project":             {map[string]string{"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099", "MEDI_APP_ENVIRONMENT": "local", "MEDI_AUTH_PROJECTID": "medi-prod"}, "MEDI_AUTH_PROJECTID"},
		"the project is blank":                               {map[string]string{"MEDI_AUTH_PROJECTID": " "}, "MEDI_AUTH_PROJECTID"},
		"the Firestore emulator is set for a real project":   {map[string]string{"FIRESTORE_EMULATOR_HOST": "localhost:8081", "MEDI_APP_ENVIRONMENT": "local", "MEDI_AUTH_PROJECTID": "medi-prod"}, "MEDI_AUTH_PROJECTID"},
		"the Auth emulator is set without the Firestore one": {map[string]string{"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099", "MEDI_APP_ENVIRONMENT": "local"}, "FIRESTORE_EMULATOR_HOST"},
	} {
		t.Run("fails when "+name, func(t *testing.T) {
			base(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one naming %s", err, tc.want)
			}
		})
	}
}
