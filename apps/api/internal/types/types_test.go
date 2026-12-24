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
		{45, "NE", 45},
		{90, "E", 90},
		{180, "S", 180},
		{270, "W", 270},
		{348, "NNW", 348},
		{349, "N", 349},
		{359, "N", 359},
		{-1, "Unknown", -1},
		{360, "Unknown", -1},
	}

	for _, tt := range tests {
		got := NewWindDirection(tt.degrees)
		if got.Cardinal != tt.wantCardinal || got.Degrees != tt.wantDegrees {
			t.Errorf("NewWindDirection(%d) = {%v, %q}, want {%v, %q}",
				tt.degrees, got.Degrees, got.Cardinal, tt.wantDegrees, tt.wantCardinal)
		}
	}
}

func TestNewWind(t *testing.T) {
	got := NewWind(10, 20, 90)
	if got.Speed.Mph != 10 || !almostEqual(got.Speed.Kph, 16.0934) {
		t.Errorf("Speed = %+v, want 10 mph / 16.0934 kph", got.Speed)
	}
	if got.Gusts.Mph != 20 || !almostEqual(got.Gusts.Kph, 32.1868) {
		t.Errorf("Gusts = %+v, want 20 mph / 32.1868 kph", got.Gusts)
	}
	if got.Direction.Cardinal != "E" {
		t.Errorf("Direction = %q, want E", got.Direction.Cardinal)
	}
}

func TestNewTemperatureFromFahrenheit(t *testing.T) {
	tests := []struct{ f, c float64 }{
		{32, 0},
		{212, 100},
		{-40, -40},
	}
	for _, tt := range tests {
		got := NewTemperatureFromFahrenheit(tt.f)
		if got.Fahrenheit != tt.f || !almostEqual(got.Celsius, tt.c) {
			t.Errorf("NewTemperatureFromFahrenheit(%v) = %+v, want C=%v", tt.f, got, tt.c)
		}
	}
}

func TestNewWeather(t *testing.T) {
	got := NewWeather(0)
	if got.Code != 0 || got.Description == "" || got.Description == "Unknown" {
		t.Errorf("NewWeather(0) = %+v, want a known description", got)
	}
	if got := NewWeather(12345); got.Description != "Unknown" {
		t.Errorf("NewWeather(12345).Description = %q, want Unknown", got.Description)
	}
}
