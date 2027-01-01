package placeregistry_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"medi/internal/placeregistry"
)

func TestNormaliseName_GivenControlAndDirectionMarks_ThenStrippedAndABadNameRefused(t *testing.T) {
	got, err := placeregistry.NormaliseName(" Red\x00 Mountain\u202e\n Pass\u2066 ")
	if err != nil || got != "Red Mountain Pass" {
		t.Errorf("got %q, %v", got, err)
	}
	longest := strings.Repeat("é", placeregistry.MaxNameRunes)
	if got, err := placeregistry.NormaliseName(longest); err != nil || got != longest {
		t.Errorf("60 accented letters: %q, %v", got, err)
	}
	for _, bad := range []string{"", "  ", "\u0007\u0008", "Mesa \xff", strings.Repeat("é", placeregistry.MaxNameRunes+1)} {
		if _, err := placeregistry.NormaliseName(bad); !errors.Is(err, placeregistry.ErrInvalidName) {
			t.Errorf("%q: err = %v, want ErrInvalidName", bad, err)
		}
	}
}

func TestNormaliseKind_GivenNoneAKnownAndAnUnknownKind_ThenOtherItselfAndAnError(t *testing.T) {
	for in, want := range map[string]string{"": placeregistry.KindOther, "pass": placeregistry.KindPass} {
		if got, err := placeregistry.NormaliseKind(in); err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := placeregistry.NormaliseKind("volcano"); !errors.Is(err, placeregistry.ErrInvalidKind) {
		t.Errorf("err = %v, want ErrInvalidKind", err)
	}
}

func TestValidPoint_GivenPointsInAndOutOfRange_ThenOnlyTheOnesInRange(t *testing.T) {
	if !placeregistry.ValidPoint(90, -180) {
		t.Error("90, -180 was refused")
	}
	for _, p := range [][2]float64{{91, 0}, {0, 181}, {math.NaN(), 0}, {0, math.NaN()}} {
		if placeregistry.ValidPoint(p[0], p[1]) {
			t.Errorf("%v was accepted", p)
		}
	}
}

func TestDistanceMiles_GivenOneDegreeOfLatitude_ThenAbout69Miles(t *testing.T) {
	if d := placeregistry.DistanceMiles(39, -107, 40, -107); math.Abs(d-69.1) > 0.2 {
		t.Errorf("distance = %v", d)
	}
}
