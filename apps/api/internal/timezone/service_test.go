package timezone

import (
	"testing"
)

func TestService_GetTimezone(t *testing.T) {
	svc, err := NewService()
	if err != nil {
		t.Fatalf("Failed to create service: %v", err)
	}

	tests := []struct {
		name      string
		latitude  float64
		longitude float64
		want      string
	}{
		{
			name:      "Aspen, Colorado",
			latitude:  39.11539,
			longitude: -107.65840,
			want:      "America/Denver",
		},
		{
			name:      "New York City",
			latitude:  40.7128,
			longitude: -74.0060,
			want:      "America/New_York",
		},
		{
			name:      "London, UK",
			latitude:  51.5074,
			longitude: -0.1278,
			want:      "Europe/London",
		},
		{
			name:      "Tokyo, Japan",
			latitude:  35.6762,
			longitude: 139.6503,
			want:      "Asia/Tokyo",
		},
		// British Columbia keeps two times here. Parks Canada puts Glacier National Park on Pacific time
		// (https://parks.canada.ca/pn-np/bc/glacier/visit/heures-hours) and the Town of Golden stays on
		// Mountain time (https://www.golden.ca/node/1555). Newer tzf data gets the pass wrong (ADR-0946).
		{
			name:      "Rogers Pass summit, British Columbia",
			latitude:  51.3009,
			longitude: -117.5195,
			want:      "America/Vancouver",
		},
		{
			name:      "Rogers Pass snow station 2A34P",
			latitude:  51.3015,
			longitude: -117.5160,
			want:      "America/Vancouver",
		},
		{
			name:      "Golden, British Columbia",
			latitude:  51.2980,
			longitude: -116.9670,
			want:      "America/Edmonton",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := svc.GetTimezone(tt.latitude, tt.longitude)
			if err != nil {
				t.Errorf("GetTimezone() error = %v", err)
				return
			}
			if got != tt.want {
				t.Errorf("GetTimezone() = %v, want %v", got, tt.want)
			}
		})
	}
}
