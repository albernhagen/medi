package timezone

import "testing"

// The offline map must put a point outside the US in a zone that isn't a US one: NWS might answer such a
// point with an empty list, which would read as "no warnings".
func TestIsUS_FollowsTheBorder(t *testing.T) {
	svc, err := NewService()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name     string
		lat, lon float64
		want     bool
	}{
		{"Red Mountain Pass, Colorado", 37.8986, -107.7123, true},
		{"Teton Pass, Wyoming", 43.4974, -110.9550, true},
		{"Mount Baker, Washington", 48.8570, -121.6690, true},
		{"Mount Washington, New Hampshire", 44.2706, -71.3033, true},
		{"Snowbowl, Arizona", 35.3300, -111.7060, true},
		{"Thompson Pass, Alaska", 61.1290, -145.7300, true},
		{"Eaglecrest, Alaska", 58.2750, -135.5150, true},
		{"Skagway, Alaska", 59.4583, -135.3139, true},
		{"Mauna Kea, Hawaii", 19.8207, -155.4680, true},
		{"San Juan, Puerto Rico", 18.4000, -66.0600, true},
		{"Rogers Pass, British Columbia", 51.3000, -117.5200, false},
		{"Whistler, British Columbia", 50.1163, -122.9574, false},
		{"Fraser, British Columbia", 59.7170, -135.0470, false},
		{"Tijuana, Mexico", 32.5000, -117.0000, false},
		{"Bridgetown, Barbados", 13.1000, -59.6000, false},
		{"Chamonix, France", 45.9237, 6.8694, false},
		{"open Pacific", 40.0000, -150.0000, false},
	} {
		zone, err := svc.GetTimezone(tt.lat, tt.lon)
		if got := err == nil && IsUS(zone); got != tt.want {
			t.Errorf("%s: IsUS(%q) = %v, want %v (lookup error %v)", tt.name, zone, got, tt.want, err)
		}
	}
	for zone := range usZones {
		if IsCanadian(zone) {
			t.Errorf("%s is in both the US and the Canadian list", zone)
		}
	}
}
