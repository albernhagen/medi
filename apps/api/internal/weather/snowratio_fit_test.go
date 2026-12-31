package weather

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"medi/internal/providers/openmeteo"
)

// fitPoint is one mountain point of the snow ratio fit data (docs/features/snow-ratio-fit-data.md): 60 days of
// past NBM and GFS hours.
type fitPoint struct {
	ID        string               `json:"id"`
	Climate   string               `json:"climate"`
	HeldOut   bool                 `json:"heldOut"`
	Latitude  float64              `json:"latitude"`
	Elevation float64              `json:"elevation"`
	NBM       map[string]fitColumn `json:"nbm"`
	GFS       map[string]fitColumn `json:"gfs"`
}

// fitColumn is a column of values; it skips the model's name, which sits beside the columns.
type fitColumn []*float64

func (c *fitColumn) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		return nil
	}
	return json.Unmarshal(data, (*[]*float64)(c))
}

// fitBlock is a 6-hour block whose NBM ratio is usable, with what the two rules make of it.
type fitBlock struct {
	// nbm is NBM's ratio. temperature is the mean ratio of the temperature-only rule and fallback of the
	// fallback rule. warmWind is the mean of airAloft.warmWind.
	nbm, temperature, fallback, warmWind float64
}

// fitData is the snow ratio fit data: the hours, shared by every point, and the points.
type fitData struct {
	Time   []string   `json:"time"`
	Points []fitPoint `json:"points"`
}

func loadFitData(t *testing.T) fitData {
	t.Helper()
	raw, err := os.ReadFile("testdata/snowratiofit/snowratiofit.json")
	if err != nil {
		t.Fatal(err)
	}
	var data fitData
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func loadFitPoints(t *testing.T) map[string][]fitBlock {
	t.Helper()
	data := loadFitData(t)
	blocks := map[string][]fitBlock{}
	for _, p := range data.Points {
		if p.ID == "snowslide-canyon" && math.Abs(p.Latitude-35.342) > 0.01 {
			t.Fatalf("snowslide-canyon is at latitude %v, want 35.342: the data is from before MEDI-478", p.Latitude)
		}
		group := p.Climate
		if !p.HeldOut {
			group = "fit"
		}
		blocks[group+"/"+p.ID] = blocksOf(p, data.Time)
	}
	return blocks
}

// blocksOf runs the API's own rules on the point's hours: nbmBlockRatio picks the blocks, and
// hourFallbackRatio gives each hour the ratio it would have without NBM's.
func blocksOf(p fitPoint, times []string) []fitBlock {
	resp := &openmeteo.ForecastAPIResponse{Elevation: p.Elevation, UpperAir: &openmeteo.UpperAirAPIResponse{}}
	resp.Hourly.Time = times
	resp.UpperAir.Hourly = openmeteo.EnsembleHourly{Time: times, Columns: map[string][]*float64{}}
	for name, column := range p.GFS {
		resp.UpperAir.Hourly.Columns[name] = column
	}
	aloft := newAirAloft(resp)
	nbm := hourlyColumns{temperature: p.NBM["temperature_2m"], precipitation: p.NBM["precipitation"], snowfall: p.NBM["snowfall"]}
	columns := []modelColumns{
		{model: ModelNcepNbmConus, hourly: nbm},
		{model: ModelGfsSeamless, hourly: hourlyColumns{temperature: p.GFS["temperature_2m"]}},
	}
	var blocks []fitBlock
	for start := 0; start < len(times); start += snowRatioBlockHours {
		ratio, ok := nbmBlockRatio(&nbm, start, start+snowRatioBlockHours)
		if !ok {
			continue
		}
		b := fitBlock{nbm: ratio}
		for i := start; i < start+snowRatioBlockHours; i++ {
			surface := (*p.NBM["temperature_2m"][i] + *p.GFS["temperature_2m"][i]) / 2
			fallback, _ := hourFallbackRatio(columns, aloft, i)
			b.temperature += temperatureSnowRatio(surface) / snowRatioBlockHours
			b.fallback += fallback / snowRatioBlockHours
			b.warmWind += aloft.warmWind(i, surface) / snowRatioBlockHours
		}
		blocks = append(blocks, b)
	}
	return blocks
}

func temperatureOnly(b fitBlock) float64 { return b.temperature }
func fallbackRule(b fitBlock) float64    { return b.fallback }

// offBy is how far the rule's mean ratio is from NBM's, as a share of NBM's.
func offBy(blocks []fitBlock, rule func(fitBlock) float64) float64 {
	var got, want float64
	for _, b := range blocks {
		got, want = got+rule(b), want+b.nbm
	}
	return got/want - 1
}

// meanError is the rule's mean absolute error against NBM's ratio.
func meanError(blocks []fitBlock, rule func(fitBlock) float64) float64 {
	total := 0.0
	for _, b := range blocks {
		total += math.Abs(rule(b) - b.nbm)
	}
	return total / float64(len(blocks))
}

// fitLoss is the least-squares warmWindRatioLoss over the blocks, before the limits.
func fitLoss(blocks []fitBlock) float64 {
	var xy, xx float64
	for _, b := range blocks {
		xy, xx = xy+b.warmWind*(b.temperature-b.nbm), xx+b.warmWind*b.warmWind
	}
	return xy / xx
}

func group(points map[string][]fitBlock, names ...string) []fitBlock {
	var out []fitBlock
	for _, name := range names {
		out = append(out, points[name]...)
	}
	return out
}

var fitNames = []string{"fit/schweitzer-basin", "fit/mt-hood", "fit/palisades-tahoe", "fit/snowslide-canyon",
	"fit/red-mountain-pass", "fit/berthoud-summit", "fit/alta", "fit/teton-pass"}

func TestFallbackRatio_TheCoefficientIsTheLeastSquaresFitOnTheEightFitPoints(t *testing.T) {
	blocks := group(loadFitPoints(t), fitNames...)
	if len(blocks) != 170 {
		t.Fatalf("%d blocks, want the 170 the ADR gives", len(blocks))
	}
	if got := fitLoss(blocks); math.Abs(got-warmWindRatioLoss) > 0.0001 {
		t.Errorf("fitted loss = %.5f, but warmWindRatioLoss = %v", got, warmWindRatioLoss)
	}
	most := 0.0
	for _, b := range blocks {
		most = max(most, b.warmWind*warmWindRatioLoss)
	}
	if most > maxWarmWindRatioLoss || most < maxWarmWindRatioLoss-0.2 {
		t.Errorf("the most a fit block loses is %.2f, want just under maxWarmWindRatioLoss = %v", most, maxWarmWindRatioLoss)
	}
}

func TestFallbackRatio_GivenHeldOutMaritimePoints_ThenItsRatioIsWithin15PercentOfNbms(t *testing.T) {
	points := loadFitPoints(t)
	both := []string{"maritime/stevens-pass", "maritime/mt-baker"}
	for name, blocks := range map[string][]fitBlock{
		both[0]: points[both[0]], both[1]: points[both[1]], "both": group(points, both...),
	} {
		if len(blocks) < 20 {
			t.Fatalf("%s: %d usable blocks", name, len(blocks))
		}
		off := offBy(blocks, fallbackRule)
		t.Logf("%s: %d blocks, mean ratio %+.1f%% from NBM's, mean error %.2f", name, len(blocks), 100*off, meanError(blocks, fallbackRule))
		if math.Abs(off) > 0.15 {
			t.Errorf("%s: the fallback's mean ratio is %+.1f%% from NBM's, want within 15%%", name, 100*off)
		}
	}
}

func TestFallbackRatio_GivenHeldOutInlandPoints_ThenItsErrorIsNoLargerThanTheTemperatureRules(t *testing.T) {
	blocks := group(loadFitPoints(t), "inland/wolf-creek-pass", "inland/big-sky")
	if len(blocks) < 20 {
		t.Fatalf("%d usable blocks", len(blocks))
	}
	got, before := meanError(blocks, fallbackRule), meanError(blocks, temperatureOnly)
	t.Logf("%d blocks: mean error %.3f, the temperature rule's %.3f", len(blocks), got, before)
	if got > before {
		t.Errorf("mean error = %.3f, want no more than the temperature rule's %.3f", got, before)
	}
}

// The held-out points had little warm wind, so they can't show what the rule gains. This leaves out each fit
// point in turn, fits on the other seven and checks the one left out.
func TestFallbackRatio_GivenEachFitPointLeftOut_ThenTheRuleBeatsTheTemperatureRule(t *testing.T) {
	points := loadFitPoints(t)
	var got, before float64
	for i, name := range fitNames {
		var others []string
		others = append(append(others, fitNames[:i]...), fitNames[i+1:]...)
		loss := fitLoss(group(points, others...))
		rule := func(b fitBlock) float64 { return max(minSnowRatio, b.temperature-loss*b.warmWind) }
		t.Logf("%s: loss %.4f, mean ratio %+.0f%% from NBM's (temperature rule %+.0f%%), mean error %.2f (%.2f)", name, loss,
			100*offBy(points[name], rule), 100*offBy(points[name], temperatureOnly), meanError(points[name], rule), meanError(points[name], temperatureOnly))
		got += meanError(points[name], rule) / float64(len(fitNames))
		before += meanError(points[name], temperatureOnly) / float64(len(fitNames))
	}
	t.Logf("mean error over the points: %.2f, the temperature rule's %.2f", got, before)
	if got > before-0.2 {
		t.Errorf("mean error = %.2f, want at least 0.2 under the temperature rule's %.2f", got, before)
	}
}
