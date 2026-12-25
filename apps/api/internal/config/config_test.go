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
