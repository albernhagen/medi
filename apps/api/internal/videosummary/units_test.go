package videosummary

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// MEDI-985. Invented talk with every number the answers below use.
const saidNumbers = "Invented talk. Revelstoke gets 5 to 9 inches, Kicking Horse 10 by the ninth, maybe 15 or 20. 8, 9, 70, 800. " +
	"Gusts near 50, highs in the 20s, 12 hours slower, snow level 7000, above 9000 feet, Highway 550 and I 70. " +
	"A 40 percent chance, 1 in 3, 2 storms, 3 days, around 2 in the afternoon, Kettle Gap 8 out of 10, 5 and a half inches."

// parseLine returns what parse keeps of one line, beside a good takeaway.
func parseLine(t *testing.T, field, text string) (kept string, dropped []drop) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"covered": true, "takeaway": "Snow.", field: text})
	got, dropped, err := parse(string(raw), saidNumbers, true)
	if err != nil {
		t.Fatalf("parse(%q): %v", text, err)
	}
	return got.Amounts + got.DependsOn + got.Changed + got.WindAndTemperature + got.RestOfState, dropped
}

func TestParse_LeavesOutASnowAmountWithNoUnit(t *testing.T) {
	const bare = "Kicking Horse: 10 by the close of Jan 9."
	const whole = "Revelstoke: 5 to 9 inches by Jan 9."
	for text, want := range map[string]string{
		bare:               "",
		whole + " " + bare: whole,
		bare + " " + whole: whole,
		"Revelstoke: 5 to 9 inches; Kicking Horse: 10.": "Revelstoke: 5 to 9 inches.",
		"Kicking Horse: 10, Revelstoke: 5 to 9 inches.": "",
		"Kicking Horse: 10 to 15.":                      "",
		"Kicking Horse: 10-15 by Friday.":               "",
		"Kicking Horse gets 10 or more by Jan 9.":       "",
		"Kicking Horse could see 10 of new snow.":       "",
		"Kicking Horse: ten by Jan 9.":                  "",
		"Up to 20.":                                     "",
		"Kicking Horse could get 10 this weekend.":      "",
		`He says "Gusts near 50." Kicking Horse: 10.`:   `He says "Gusts near 50."`,
	} {
		for _, field := range []string{"amounts", "restOfState", "dependsOn", "changed"} {
			kept, dropped := parseLine(t, field, text)
			if kept != want || len(dropped) != 1 || dropped[0].field != field {
				t.Errorf("%s %q: parse = %q, %v; want %q and one note", field, text, kept, dropped, want)
			}
		}
	}
}

func TestParse_KeepsAmountsWithAUnitAndOtherNumbers(t *testing.T) {
	for _, text := range []string{
		"Kicking Horse: 10 inches by the close of Jan 9.",
		"Kicking Horse: 10 to 15 inches.",
		"Kicking Horse: 10 or more inches.",
		"Kicking Horse: 10 more inches by Jan 9.",
		"Kicking Horse: 5 and a half inches.",
		"A 10-inch day at Kicking Horse.",
		"Kicking Horse: 10 in by Friday.",
		"Jan 9 to 10 at Revelstoke, 5 to 9 inches.",
		"Jan 9 to 10, then Jan 12.",
		"He also lists Jan 5, 8 and 9.",
		"About 12 hours slower than before.",
		"Gusts near 50 on Jan 8.",
		"Winds of 20 to 50 on the ridges.",
		"Highs in the 20s by Jan 9.",
		"Snow level near 7000 on Jan 9.",
		"Snow above 9,000 feet.",
		"Highway 550 at risk, and I-70 on Jan 9.",
		"U.S. 550 and Interstate 70 on Jan 9.",
		"Snow line near 800 on Jan 9.",
		"Gusts of 50 to 70 mph.",
		"A high near 20 on Jan 9.",
		"Colder, down to 10 on Jan 9.",
		"A 40 percent chance, or 1 in 3.",
		"He counts 2 storms in 3 days.",
		"Starting around 2 in the afternoon on Jan 9.",
		"He calls it 8 out of 10.",
		"The one on Jan 9 is the one to watch.",
	} {
		// windAndTemperature takes its numbers as wind or temperature, so amounts is the strict line.
		if kept, dropped := parseLine(t, "amounts", text); kept != text || len(dropped) != 0 {
			t.Errorf("%q: parse = %q, %v", text, kept, dropped)
		}
	}
	const wind = "Ridges 20 to 50, and 15 at the base."
	if kept, dropped := parseLine(t, "windAndTemperature", wind); kept != wind || len(dropped) != 0 {
		t.Errorf("%q: parse = %q, %v", wind, kept, dropped)
	}
	if kept, _ := parseLine(t, "windAndTemperature", "Windy on Jan 9, with 10 of snow."); kept != "" {
		t.Errorf("snow in the wind line: %q", kept)
	}
}

func TestParse_SnowAmountsWithNoUnitInTheTakeawayAndStorms(t *testing.T) {
	answer := `{"covered": true, "takeaway": "The next storm is Jan 9. Kicking Horse could get 10.",
		"storms": [{"when": "Jan 9", "what": "The one to watch. Kicking Horse gets 10."}]}`
	got, dropped, err := parse(answer, saidNumbers, true)
	if err != nil || got.Takeaway != "The next storm is Jan 9." || len(got.Storms) != 1 || got.Storms[0].What != "The one to watch." || len(dropped) != 2 {
		t.Errorf("parse = %+v, %v, %v", got, dropped, err)
	}
	// A takeaway that is nothing but the amount is asked for again, and a storm with no words left drops the list.
	answer = `{"covered": true, "takeaway": "Kicking Horse gets 10.", "storms": [{"when": "Jan 9", "what": "Kicking Horse gets 10."}]}`
	got, dropped, err = parse(answer, saidNumbers, true)
	if err == nil || err.Error() != "videosummary: the answer failed a check: takeaway: a snow amount with no unit" || !got.empty() ||
		len(dropped) != 1 || dropped[0].field != "storms" {
		t.Errorf("parse = %+v, %v, %v", got, dropped, err)
	}
}

func TestParse_LeavesOutALineThatOnlySaysHeGaveNothing(t *testing.T) {
	for _, text := range []string{
		"No amount given for the San Juans or Mineral County.",
		"No amount given for the San Juans or Mineral County. He mentions Colorado with no figure.",
		"No amounts for the San Juans, with no figure.",
		"No snow totals yet.",
		"He gives no figure for Mineral County.",
		"No date given.",
		"No wind or amount given.",
		"He did not say how sure he is.",
		// The amount goes, and then only the words before it are left.
		"No amount given for the San Juans. Statewide, 10 by Jan 9.",
	} {
		for _, field := range []string{"amounts", "dependsOn", "changed", "windAndTemperature", "restOfState"} {
			if field == "windAndTemperature" && strings.HasSuffix(text, "by Jan 9.") {
				continue // its bare numbers are wind or temperature
			}
			if kept, _ := parseLine(t, field, text); kept != "" {
				t.Errorf("%s %q: kept %q", field, text, kept)
			}
		}
	}
	for _, text := range []string{
		"No amount given for the San Juans. Statewide, 5 to 9 inches.",
		"No snow for Kettle Gap.",
		"He gives no new snow to Kettle Gap.",
		"Favored, with no figure.",
		"He mentions 2 storms with no total.",
	} {
		if kept, dropped := parseLine(t, "amounts", text); kept != text {
			t.Errorf("%q: parse = %q, %v", text, kept, dropped)
		}
	}
}

func TestBorrowed_PrefersTheCurrentRules(t *testing.T) {
	ctx := context.Background()
	_, _, m, tr, _ := setup("")
	// Hinsdale County sorts before Mineral County.
	for _, s := range []Summary{
		{Place: Place{County: "Hinsdale County", State: "Colorado", Country: "US"}, Format: 4, Content: Content{Takeaway: "Old."}},
		{Place: mineral, Format: CurrentFormat, Content: Content{Takeaway: "New."}},
	} {
		s.VideoID = "aaaaaaaaaa1"
		_ = m.Put(ctx, s)
	}
	if got, err := NewReader(tr, m).Get(ctx, ouray); err != nil || got.Takeaway != "New." {
		t.Errorf("Get = %+v, %v", got, err)
	}
}

// MEDI-985. New rules are a new format. Until a county is written again, its region still shows what is stored:
// a summary since format 4 was written for the whole region, and one whose rewrite was refused keeps its text.
func TestBorrowed_KeepsShowingAfterTheRulesChange(t *testing.T) {
	ctx := context.Background()
	old := Content{Takeaway: "Snow for the San Juans."}
	for name, stored := range map[string]Summary{
		"format 4":                    {Format: 4, Content: old},
		"its rewrite was refused":     {Format: CurrentFormat, Failures: 1, Earlier: old},
		"its rewrite was not covered": {Format: CurrentFormat, Earlier: old},
	} {
		_, _, m, tr, _ := setup("")
		stored.VideoID, stored.Place = "aaaaaaaaaa1", mineral
		_ = m.Put(ctx, stored)
		if got, err := NewReader(tr, m).Get(ctx, ouray); err != nil || got.Takeaway != old.Takeaway {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}
