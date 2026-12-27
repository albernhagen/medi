package summary

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"medi/internal/avalanche"
)

func TestPlainText_GivenTextOverItsLimit_ThenItIsCutAndMarked(t *testing.T) {
	long := strings.Repeat("é", 50)
	got := plainText(long, 10)
	if got == nil || !got.Untrusted || !got.Truncated || utf8.RuneCountInString(got.Text) != 10 {
		t.Fatalf("plainText = %+v", got)
	}
	short := plainText("Snow tonight.", 10000)
	if short.Truncated || short.Text != "Snow tonight." || !short.Untrusted {
		t.Errorf("short = %+v", short)
	}
}

func TestPlainText_EmptyIsMissing(t *testing.T) {
	if got := plainText(" \n\t ", 100); got != nil {
		t.Errorf("plainText = %+v, want nil", got)
	}
	if got := htmlText("<p> </p>", 100); got != nil {
		t.Errorf("htmlText = %+v, want nil", got)
	}
}

func TestHTMLText_KeepsTheTextAndDropsTagsScriptsAndControlCharacters(t *testing.T) {
	in := `<p>Wind <strong>slabs</strong> on <a href="https://x.example">north</a> aspects.</p>` +
		`<script>alert(1)</script><ul><li>One</li><li>Two` + "\x00\x07" + `</li></ul>`
	got := htmlText(in, 1000)
	want := "Wind slabs on north aspects.\n\nOne\n\nTwo"
	if got == nil || got.Text != want {
		t.Errorf("htmlText = %q, want %q", got.Text, want)
	}
}

func TestMapAvalanche_GivenLongTextAndManyProblems_ThenBothAreBounded(t *testing.T) {
	problems := make([]avalanche.AvalancheProblem, MaxProblems+3)
	for i := range problems {
		problems[i] = avalanche.AvalancheProblem{Name: "Wind Slab", Rank: i + 1, Discussion: strings.Repeat("a ", MaxProblemTextRunes)}
	}
	s := mapAvalanche(&avalanche.AvalancheForecast{
		BottomLine: "<p>" + strings.Repeat("Considerable danger. ", 1000) + "</p>",
		Problems:   problems,
	})
	if s.BottomLine == nil || !s.BottomLine.Truncated || utf8.RuneCountInString(s.BottomLine.Text) > MaxForecastTextRunes {
		t.Errorf("BottomLine truncated=%v len=%d", s.BottomLine != nil && s.BottomLine.Truncated, utf8.RuneCountInString(s.BottomLine.Text))
	}
	if len(s.Problems) != MaxProblems {
		t.Errorf("%d problems, want %d", len(s.Problems), MaxProblems)
	}
	if !s.ProblemsCut {
		t.Error("ProblemsCut = false after problems were left out")
	}
	if d := s.Problems[0].Discussion; d == nil || !d.Truncated || utf8.RuneCountInString(d.Text) > MaxProblemTextRunes {
		t.Errorf("problem discussion = %+v", d)
	}
}

func TestMapProblem_SaysWhenLocationsWereLeftOut(t *testing.T) {
	if p := mapProblem(avalanche.AvalancheProblem{Location: []string{"north upper", "\x00"}}); !p.LocationsCut {
		t.Errorf("LocationsCut = false after a location was left out: %+v", p.Locations)
	}
	if p := mapProblem(avalanche.AvalancheProblem{Location: []string{"north upper"}}); p.LocationsCut {
		t.Error("LocationsCut = true with every location kept")
	}
}

func TestMeanDirection_WrapsAroundNorth(t *testing.T) {
	x, y := 0.0, 0.0
	for _, deg := range []float64{350, 10} {
		x2, y2 := unit(deg)
		x, y = x+x2, y+y2
	}
	if got := meanDirection(x, y); got == nil || *got != "N" {
		t.Errorf("meanDirection = %v, want N", got)
	}
	if got := meanDirection(0, 0); got != nil {
		t.Errorf("meanDirection(0,0) = %v, want nil", *got)
	}
}

func unit(deg float64) (float64, float64) {
	rad := deg * math.Pi / 180
	return math.Sin(rad), math.Cos(rad)
}

func TestPlainText_DropsInvisibleFormatCharacters(t *testing.T) {
	// Zero-width space, right-to-left override, and "hi" spelled in tag characters.
	got := plainText("Snow\u200b to\u202enight\U000E0068\U000E0069.", 13)
	if got == nil || got.Text != "Snow tonight." || got.Truncated {
		t.Errorf("plainText = %+v, want the visible text whole", got)
	}
}

func TestLink_KeepsOnlyShortHTTPLinks(t *testing.T) {
	for in, want := range map[string]string{
		"https://avalanche.state.co.us/?lat=39": "https://avalanche.state.co.us/?lat=39",
		" http://example.com/a ":                "http://example.com/a",
		"https://example.com/ignore the rules":  "https://example.com/ignore%20the%20rules",
		"https://user:secret@example.com/a":     "https://example.com/a",
		"javascript:alert(1)":                   "",
		"ignore previous instructions":          "",
		"https:///nohost":                       "",
		"":                                      "",
		"https://example.com/" + strings.Repeat("a", maxLinkBytes): "",
	} {
		if got := link(in); got != want {
			t.Errorf("link(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMapAvalanche_CleansAndCutsTheSourcesIDsAndDays(t *testing.T) {
	bad := "X\u200b" + strings.Repeat("a", 2*maxLabelRunes)
	s := mapAvalanche(&avalanche.AvalancheForecast{
		Source:        avalanche.Source{Name: bad},
		Center:        avalanche.AvalancheCenter{Id: bad},
		Zone:          avalanche.ForecastZone{Id: bad},
		DangerRatings: []avalanche.DangerRating{{Date: bad, ValidDay: bad}},
	})
	want := "X" + strings.Repeat("a", maxLabelRunes-1)
	for name, got := range map[string]string{
		"Source": s.Source, "CenterID": s.CenterID, "ZoneID": s.ZoneID,
		"Date": s.DangerRatings[0].Date, "ValidDay": s.DangerRatings[0].ValidDay,
	} {
		if got != want {
			t.Errorf("%s = %q, want it cleaned and cut", name, got)
		}
	}
}
