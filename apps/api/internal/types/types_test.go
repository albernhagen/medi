package types

import (
	"math"
	"testing"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestNewWindDirection(t *testing.T) {
	tests := []struct {
		degrees      int
		wantCardinal string
		wantDegrees  float64
	}{
		{0, "N", 0},
		{11, "N", 11},
		{12, "NNE", 12},
		{90, "E", 90},
		{180, "S", 180},
		{270, "W", 270},
		{348, "NNW", 348},
		{349, "N", 349},
		{-1, "Unknown", -1},
		{360, "Unknown", -1},
	}

	for _, tt := range tests {
		got := NewWindDirection(tt.degrees)
		if got.Cardinal != tt.wantCardinal || got.Degrees != tt.wantDegrees {
			t.Errorf("NewWindDirection(%d) = {%v, %q}, want {%v, %q}", tt.degrees, got.Degrees, got.Cardinal, tt.wantDegrees, tt.wantCardinal)
		}
	}
}

func TestNewWind(t *testing.T) {
	w := NewWind(10, 20, 225)
	if w.Speed.Mph != 10 || !almostEqual(w.Speed.Kph, 16.0934) {
		t.Errorf("Speed = %+v, want 10 mph / 16.0934 kph", w.Speed)
	}
	if w.Gusts.Mph != 20 {
		t.Errorf("Gusts.Mph = %v, want 20", w.Gusts.Mph)
	}
	if w.Direction.Cardinal != "SW" {
		t.Errorf("Direction.Cardinal = %q, want SW", w.Direction.Cardinal)
	}
}

func TestUnitConversions(t *testing.T) {
	if got := NewTemperatureFromFahrenheit(212).Celsius; !almostEqual(got, 100) {
		t.Errorf("212°F = %v°C, want 100", got)
	}
	if got := NewTemperatureFromFahrenheit(32).Celsius; !almostEqual(got, 0) {
		t.Errorf("32°F = %v°C, want 0", got)
	}
	if got := NewElevationFromFeet(1000).Meters; !almostEqual(got, 304.8) {
		t.Errorf("1000 ft = %v m, want 304.8", got)
	}
	if got := NewSnowDepthFromFeet(2).Meters; !almostEqual(got, 0.6096) {
		t.Errorf("2 ft = %v m, want 0.6096", got)
	}
	if got := NewPrecipitationFromInches(2).Mm; !almostEqual(got, 50.8) {
		t.Errorf("2 in = %v mm, want 50.8", got)
	}
}

func TestNewWeather(t *testing.T) {
	if got := NewWeather(73); got.Code != 73 || got.Description != "Snow fall: Moderate intensity" {
		t.Errorf("NewWeather(73) = %+v", got)
	}
	if got := NewWeather(42); got.Description != "Unknown" {
		t.Errorf("NewWeather(42).Description = %q, want Unknown", got.Description)
	}
}
