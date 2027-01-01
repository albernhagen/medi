package firestorelog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"medi/internal/avalanchelog"
)

// entries are n reports of one avalanche each, with random-looking IDs and places, a day apart every 40.
func entries(n int) []avalanchelog.SeasonEntry {
	out := make([]avalanchelog.SeasonEntry, n)
	for i := range out {
		sum := sha256.Sum256(fmt.Append(nil, i))
		id, size := hex.EncodeToString(sum[:16]), 1+float64(sum[17]%8)/2
		out[i] = avalanchelog.SeasonEntry{SourceID: id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:],
			ObservedOn: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i/40%365).Format(time.DateOnly),
			Latitude:   37 + float64(sum[18])/64 + float64(sum[19])/1e5, Longitude: -109 + float64(sum[20])/64 + float64(sum[21])/1e5,
			Avalanches: []avalanchelog.Avalanche{{DestructiveSize: &size, Trigger: avalanchelog.TriggerNatural, Type: avalanchelog.TypeSlab,
				Problem: avalanchelog.ProblemWindSlab, Aspects: []string{avalanchelog.Aspects[sum[22]%8]}, Elevations: []string{avalanchelog.NearTreeline}}}}
	}
	return out
}

func TestPack_GivenASeasonOfThreeTimesTheAverage_ThenItFitsManyTimes(t *testing.T) {
	data, whole, err := pack(entries(9_000), maxSeasonBytes)
	if err != nil || !whole {
		t.Fatalf("whole %v, %v", whole, err)
	}
	t.Logf("9,000 reports are %d bytes, %.0f each", len(data), float64(len(data))/9_000)
}

func TestPack_GivenTooMany_ThenTheNewestStayAndItIsNotWhole(t *testing.T) {
	all := entries(2_000)
	data, whole, err := pack(all, 50_000)
	if err != nil || whole || len(data) > 50_000 {
		t.Fatalf("whole %v, %d bytes, %v", whole, len(data), err)
	}
	got, err := unpack(data)
	if err != nil || len(got) < 500 || len(got) >= 2_000 {
		t.Fatalf("%d reports are left, %v", len(got), err)
	}
	if first, last := got[0].ObservedOn, got[len(got)-1].ObservedOn; first != "2026-11-19" || last <= "2026-10-01" {
		t.Errorf("they go from %s back to %s, want the newest", first, last)
	}
}
