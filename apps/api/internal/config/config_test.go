package config

import (
	"strings"
	"testing"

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
