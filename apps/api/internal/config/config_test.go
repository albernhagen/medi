package config

import (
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
	t.Run("Open-Meteo cap and cache time default to 8000 and 1h", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.OpenMeteo.DailyCap != 8000 || cfg.OpenMeteo.CacheTTL != time.Hour {
			t.Errorf("OpenMeteo = %+v, want cap 8000 and 1h", cfg.OpenMeteo)
		}
	})
	t.Run("reads MEDI_OPENMETEO_DAILYCAP and MEDI_OPENMETEO_CACHETTL", func(t *testing.T) {
		viper.Reset()
		t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
		t.Setenv("MEDI_OPENMETEO_DAILYCAP", "500")
		t.Setenv("MEDI_OPENMETEO_CACHETTL", "30m")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.OpenMeteo.DailyCap != 500 || cfg.OpenMeteo.CacheTTL != 30*time.Minute {
			t.Errorf("OpenMeteo = %+v, want cap 500 and 30m", cfg.OpenMeteo)
		}
	})
	for name, tc := range map[string]struct{ key, val string }{
		"cap is 0":            {"MEDI_OPENMETEO_DAILYCAP", "0"},
		"cap passes the tier": {"MEDI_OPENMETEO_DAILYCAP", "10001"},
		"cache time is 0":     {"MEDI_OPENMETEO_CACHETTL", "0s"},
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
	t.Run("defaults to the demo-medi project, no invited email and no emulator", func(t *testing.T) {
		base(t)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.ProjectID != "demo-medi" || cfg.Auth.AllowedEmail != "" || cfg.Auth.EmulatorHost != "" {
			t.Errorf("Auth = %+v", cfg.Auth)
		}
	})
	t.Run("reads the invited email and starts with the emulator locally", func(t *testing.T) {
		base(t)
		t.Setenv("MEDI_AUTH_ALLOWEDEMAIL", "friend@example.com")
		t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "firebase-emulators:9099")
		t.Setenv("MEDI_APP_ENVIRONMENT", "local")
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Auth.AllowedEmail != "friend@example.com" || cfg.Auth.EmulatorHost != "firebase-emulators:9099" || !cfg.IsLocal() {
			t.Errorf("cfg = %+v", cfg)
		}
	})
	for name, env := range map[string]map[string]string{
		"the emulator is set and the environment is unset":      {"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099"},
		"the emulator is set and the environment is production": {"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099", "MEDI_APP_ENVIRONMENT": "production"},
		"the emulator is set on Cloud Run":                      {"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099", "MEDI_APP_ENVIRONMENT": "local", "K_SERVICE": "api"},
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
		"the emulator is set for a real project": {map[string]string{"FIREBASE_AUTH_EMULATOR_HOST": "localhost:9099", "MEDI_APP_ENVIRONMENT": "local", "MEDI_AUTH_PROJECTID": "medi-prod"}, "MEDI_AUTH_PROJECTID"},
		"the project is blank":                   {map[string]string{"MEDI_AUTH_PROJECTID": " "}, "MEDI_AUTH_PROJECTID"},
		"the invited email has no @":             {map[string]string{"MEDI_AUTH_ALLOWEDEMAIL": "friend"}, "MEDI_AUTH_ALLOWEDEMAIL"},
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
