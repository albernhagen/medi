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
	"A 40 percent chance, 1 in 3, 2 storms, 3 days, around 2 in the afternoon, Kettle Gap 8 out of 10, 5 and a half inches. " +
	"Maybe a foot, 2½ feet, 1½ to 2 feet. He puts it at 50/50, or 60-40, or 50 to 50."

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
		"Kicking Horse: 2½ feet by Jan 9.",
		"Kicking Horse: 1½ to 2 feet.",
		"Kicking Horse: 2 and ½ feet by Jan 9.",
		"He puts it at 50/50.",
		"He puts it at 50-50 for now.",
		"He calls it 50 to 50.",
		"He leans 60-40 for the south.",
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

// The part that goes may hold the condition on an amount that would stay.
func TestParse_DropsTheLineWhenTheAmountLeftOutCarriesACondition(t *testing.T) {
	for _, text := range []string{
		"Revelstoke: 5 to 9 inches; only with a southern track, otherwise 8.",
		"Revelstoke: 5 to 9 inches. If the low stays north, 8.",
		"Revelstoke: 5 to 9 inches. Unless it splits, Kicking Horse gets 10.",
	} {
		if kept, dropped := parseLine(t, "amounts", text); kept != "" || len(dropped) != 1 || dropped[0].reason != errNoUnit {
			t.Errorf("%q: parse = %q, %v", text, kept, dropped)
		}
	}
}

func TestParse_SnowAmountsWithNoUnitInTheTakeawayAndStorms(t *testing.T) {
	answer := `{"covered": true, "takeaway": "The next storm is Jan 9. Kicking Horse could get 10.",
		"storms": [{"when": "Jan 9", "what": "The one to watch. Kicking Horse gets 10."}]}`
	// A takeaway that lost a sentence is asked for again; what is left of it is kept in case that fails too.
	got, dropped, err := parse(answer, saidNumbers, true)
	if err == nil || err.Error() != "videosummary: the answer failed a check: takeaway: a snow amount with no unit" ||
		got.Takeaway != "The next storm is Jan 9." || len(got.Storms) != 1 || got.Storms[0].What != "The one to watch." ||
		len(dropped) != 1 || dropped[0].field != "storms" {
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
		"He mentions Colorado with no figure.",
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
		"He mentions a foot at Wolf Creek with no total.",
		"He names the San Juans the winner with no number.",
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

func TestGet_AsksAgainForATakeawayThatLostASentence(t *testing.T) {
	const cut = `{"covered": true, "takeaway": "Snow Jan 9. Kicking Horse could get 10."}`
	const whole = `{"covered": true, "takeaway": "Snow Jan 9 for Kicking Horse."}`
	for name, tc := range map[string]struct{ second, want string }{
		"the second answer is whole":      {whole, "Snow Jan 9 for Kicking Horse."},
		"the second answer is cut too":    {cut, "Snow Jan 9."},
		"the second answer can't be read": {"x", "Snow Jan 9."},
	} {
		svc, c, _, _, _ := setup("")
		asked := inTurn(c, cut, tc.second)
		got, err := svc.Get(context.Background(), ouray)
		if err != nil || got.Takeaway != tc.want || len(*asked) != 2 {
			t.Errorf("%s: %+v, %v, %d requests", name, got.Content, err, len(*asked))
		}
	}
}

// What is left of a cut takeaway stays, with its answer's lines, when the second answer has other lines and none.
func TestGet_KeepsTheCutTakeawayWhenTheSecondAnswerHasNone(t *testing.T) {
	const first = `{"covered": true, "takeaway": "Snow Jan 9. Kicking Horse could get 10.", "amounts": "San Juans: 8 to 14 inches."}`
	for name, second := range map[string]string{
		"nothing left of it":       `{"covered": true, "takeaway": "Kicking Horse could get 10.", "amounts": "San Juans: 8 inches."}`,
		"it fails another check":   `{"covered": true, "takeaway": "Snow, 99 inches.", "amounts": "San Juans: 8 inches."}`,
		"it is empty":              `{"covered": true, "takeaway": "", "amounts": "San Juans: 8 inches."}`,
		"only the rest of state":   `{"covered": true, "takeaway": "", "restOfState": "The Front Range gets 2 inches."}`,
		"the answer says no cover": `{"covered": false}`,
	} {
		svc, c, _, _, _ := setup("")
		asked := inTurn(c, first, second)
		got, err := svc.Get(context.Background(), ouray)
		if err != nil || got.Takeaway != "Snow Jan 9." || got.Amounts != "San Juans: 8 to 14 inches." ||
			got.RestOfState != "" || len(*asked) != 2 {
			t.Errorf("%s: %+v, %v, %d requests", name, got.Content, err, len(*asked))
		}
	}
}

// Text from before format 4 was for one county, and stays there, whatever the format of the document holding it.
func TestBorrowed_NotTheEarlierTextOfOneCounty(t *testing.T) {
	ctx := context.Background()
	old := Content{Takeaway: "Snow for the passes."}
	for name, stored := range map[string]Summary{
		"format 3":                {Format: 3, Content: old},
		"a refused rewrite of 3":  {Format: CurrentFormat, Failures: 1, Earlier: old, EarlierFormat: 3},
		"a refused 4 that kept 3": {Format: 4, Failures: 1, Earlier: old, EarlierFormat: 3},
		"no format stored":        {Format: CurrentFormat, Failures: 1, Earlier: old},
	} {
		_, _, m, tr, _ := setup("")
		stored.VideoID, stored.Place = "aaaaaaaaaa1", mineral
		_ = m.Put(ctx, stored)
		if got, err := NewReader(tr, m).Get(ctx, ouray); err != nil || got.Found() {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// A rewrite that gives no text keeps the old text with its format, through the tries after it too.
func TestEnsure_KeepsTheFormatOfTheTextItKeeps(t *testing.T) {
	ctx := context.Background()
	svc, _, m, _, now := setup("x")
	old := Summary{VideoID: "aaaaaaaaaa1", Place: mineral, Format: 3, Content: Content{Takeaway: "Old."}}
	_ = m.Put(ctx, old)
	for try := 1; try <= 2; try++ {
		if _, _, err := svc.ensure(ctx, transcript(), mineral, true); err == nil {
			t.Fatalf("try %d: no error", try)
		}
		got, _, _ := m.Get(ctx, Key(old.VideoID, mineral))
		if got.Failures != try || got.Earlier.Takeaway != "Old." || got.EarlierFormat != 3 {
			t.Errorf("try %d: %+v", try, got)
		}
		*now = now.Add(failureWait)
	}
}

// MEDI-985. New rules are a new format. Until a county is written again, its region still shows what is stored:
// a summary since format 4 was written for the whole region, and one whose rewrite was refused keeps its text.
func TestBorrowed_KeepsShowingAfterTheRulesChange(t *testing.T) {
	ctx := context.Background()
	old := Content{Takeaway: "Snow for the San Juans."}
	for name, stored := range map[string]Summary{
		"format 4":                    {Format: 4, Content: old},
		"its rewrite was refused":     {Format: CurrentFormat, Failures: 1, Earlier: old, EarlierFormat: 4},
		"its rewrite was not covered": {Format: CurrentFormat, Earlier: old, EarlierFormat: 4},
		// After the next change of format, the refused document is an older one itself.
		"an older refused rewrite": {Format: 4, Failures: 1, Earlier: old, EarlierFormat: 4},
	} {
		_, _, m, tr, _ := setup("")
		stored.VideoID, stored.Place = "aaaaaaaaaa1", mineral
		_ = m.Put(ctx, stored)
		if got, err := NewReader(tr, m).Get(ctx, ouray); err != nil || got.Takeaway != old.Takeaway {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}
