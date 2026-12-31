package weather

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"medi/internal/providers/openmeteo"
)

// The fit of the fallback snow ratio, worked out again from the committed data (MEDI-337, ADR-0274). A block
// is one of the 6-hour blocks NBM's own ratio is used for (nbmBlockRatio): that ratio is what the rule should
// give.

// fitBlock is one usable NBM block: NBM's ratio, and the rule's inputs for each of its hours.
type fitBlock struct {
	climate string
	heldOut bool
	nbm     float64
	surface []float64
	air     []aloftHour
}

type fitPoint struct {
	ID        string  `json:"id"`
	Climate   string  `json:"climate"`
	HeldOut   bool    `json:"heldOut"`
	Latitude  float64 `json:"latitude"`
	Elevation float64 `json:"elevation"`
	Nbm       struct {
		Snowfall      []*float64 `json:"snowfall"`
		Precipitation []*float64 `json:"precipitation"`
		Temperature   []*float64 `json:"temperature_2m"`
	} `json:"nbm"`
	Gfs json.RawMessage `json:"gfs"`
}

func fitBlocks(t *testing.T) []fitBlock {
	t.Helper()
	raw, err := os.ReadFile("testdata/snowratiofit/snowratiofit.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Time   []string   `json:"time"`
		Points []fitPoint `json:"points"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	var blocks []fitBlock
	for _, p := range file.Points {
		if p.ID == "snowslide-canyon" && math.Abs(p.Latitude-35.342) > 0.01 {
			t.Fatalf("snowslide-canyon is at latitude %v, want 35.342 in Arizona", p.Latitude)
		}
		var gfs struct {
			Temperature []*float64 `json:"temperature_2m"`
		}
		resp := &openmeteo.ForecastAPIResponse{UpperAir: &openmeteo.UpperAirAPIResponse{}}
		for target, body := range map[any][]byte{&gfs: p.Gfs, &resp.UpperAir.Hourly: p.Gfs} {
			if err := json.Unmarshal(body, target); err != nil {
				t.Fatal(err)
			}
		}
		resp.Hourly.Time, resp.UpperAir.Hourly.Time = file.Time, file.Time
		air := aloftHours(resp, p.Elevation)
		nbm := &hourlyColumns{snowfall: p.Nbm.Snowfall, precipitation: p.Nbm.Precipitation, temperature: p.Nbm.Temperature}
		for start := 0; start+snowRatioBlockHours <= len(file.Time); start += snowRatioBlockHours {
			ratio, ok := nbmBlockRatio(nbm, start, start+snowRatioBlockHours)
			if !ok {
				continue
			}
			b := fitBlock{climate: p.Climate, heldOut: p.HeldOut, nbm: ratio}
			for i := start; i < start+snowRatioBlockHours; i++ {
				b.surface = append(b.surface, median([]float64{*p.Nbm.Temperature[i], *gfs.Temperature[i]}))
				b.air = append(b.air, *air[i])
			}
			blocks = append(blocks, b)
		}
	}
	return blocks
}

func keep(blocks []fitBlock, ok func(fitBlock) bool) []fitBlock {
	var out []fitBlock
	for _, b := range blocks {
		if ok(b) {
			out = append(out, b)
		}
	}
	return out
}

func (b fitBlock) fitted() float64 {
	total := 0.0
	for i := range b.surface {
		total += fittedSnowRatio(b.surface[i], b.air[i])
	}
	return total / float64(len(b.surface))
}

func (b fitBlock) temperatureOnly() float64 {
	total := 0.0
	for _, f := range b.surface {
		total += temperatureSnowRatio(f)
	}
	return total / float64(len(b.surface))
}

// errorsOf is the rule's mean absolute error, and how far its average ratio is from NBM's as a share of NBM's.
func errorsOf(blocks []fitBlock, rule func(fitBlock) float64) (meanError, averageOff float64) {
	var nbm, total float64
	for _, b := range blocks {
		meanError += math.Abs(rule(b)-b.nbm) / float64(len(blocks))
		nbm, total = nbm+b.nbm, total+rule(b)
	}
	return meanError, (total - nbm) / nbm
}

func TestFittedSnowRatio_GivenHeldOutPoints_ThenItIsCloseToNbmsRatio(t *testing.T) {
	blocks := fitBlocks(t)
	of := func(climate string) []fitBlock {
		return keep(blocks, func(b fitBlock) bool { return b.heldOut && b.climate == climate })
	}

	maritime := of("maritime")
	fittedError, fittedOff := errorsOf(maritime, fitBlock.fitted)
	todayError, _ := errorsOf(maritime, fitBlock.temperatureOnly)
	t.Logf("maritime: %d blocks, average %+.1f%% from NBM, error %.2f (temperature only %.2f)", len(maritime), 100*fittedOff, fittedError, todayError)
	if len(maritime) != 44 || math.Abs(fittedOff) > 0.15 {
		t.Errorf("maritime average is %+.1f%% from NBM's over %d blocks, want within 15%% over 44", 100*fittedOff, len(maritime))
	}

	inland := of("inland")
	fittedError, fittedOff = errorsOf(inland, fitBlock.fitted)
	todayError, _ = errorsOf(inland, fitBlock.temperatureOnly)
	t.Logf("inland: %d blocks, average %+.1f%% from NBM, error %.2f (temperature only %.2f)", len(inland), 100*fittedOff, fittedError, todayError)
	if len(inland) != 22 || fittedError > todayError {
		t.Errorf("inland error = %.2f over %d blocks, want at most the temperature-only rule's %.2f over 22", fittedError, len(inland), todayError)
	}
}

// The constants are the least-squares fit over the points not held out, so new data can't leave them behind.
func TestFittedSnowRatio_GivenTheFitPoints_ThenTheConstantsAreTheirLeastSquaresFit(t *testing.T) {
	const terms = 5
	var a [terms][terms + 1]float64
	fit := keep(fitBlocks(t), func(b fitBlock) bool { return !b.heldOut })
	if len(fit) != 170 {
		t.Fatalf("%d blocks in the fit, want 170", len(fit))
	}
	for _, b := range fit {
		var x [terms]float64
		y := b.nbm
		for i, surface := range b.surface {
			inFit := temperatureSnowRatio(min(surface, nbmMaxBlockMeanF))
			aloft := max(fitMinAloftF, min(fitMaxAloftF, b.air[i].temperatureF))
			for k, v := range [terms]float64{1, inFit, aloft, (aloft - fitAloftCenterF) * (aloft - fitAloftCenterF), b.air[i].windMph} {
				x[k] += v / snowRatioBlockHours
			}
			y -= (temperatureSnowRatio(surface) - inFit) / snowRatioBlockHours
		}
		for i := range x {
			for j := range x {
				a[i][j] += x[i] * x[j]
			}
			a[i][terms] += x[i] * y
		}
	}
	// Gauss-Jordan. The normal equations are positive definite, so no row swaps are needed.
	for i := range terms {
		for j := range terms {
			if j == i {
				continue
			}
			factor := a[j][i] / a[i][i]
			for k := i; k <= terms; k++ {
				a[j][k] -= factor * a[i][k]
			}
		}
	}
	names := [terms]string{"fitBase", "fitSurface", "fitAloft", "fitAloftSquared", "fitWind"}
	have := [terms]float64{fitBase, fitSurface, fitAloft, fitAloftSquared, fitWind}
	rounding := [terms]float64{0.005, 0.0005, 0.00005, 0.00005, 0.00005}
	for i := range terms {
		if want := a[i][terms] / a[i][i]; math.Abs(have[i]-want) > rounding[i]*1.001 {
			t.Errorf("%s = %v, the data gives %.5f", names[i], have[i], want)
		}
	}
}

func TestFittedSnowRatio_GivenAnyWeather_ThenItStaysBetween5And25(t *testing.T) {
	for surface := -40.0; surface <= 60; surface += 5 {
		for aloft := -60.0; aloft <= 60; aloft += 5 {
			for wind := 0.0; wind <= 200; wind += 20 {
				if got := fittedSnowRatio(surface, aloftHour{aloft, wind}); got < 5 || got > 25 {
					t.Fatalf("ratio(%v, %v, %v) = %v, want 5 to 25", surface, aloft, wind, got)
				}
			}
		}
	}
}

func TestFittedSnowRatio_FollowsEachInput(t *testing.T) {
	base := fittedSnowRatio(24, aloftHour{12, 10})
	for name, lower := range map[string]float64{
		"warmer at the surface": fittedSnowRatio(30, aloftHour{12, 10}),
		"warmer aloft":          fittedSnowRatio(24, aloftHour{24, 10}),
		"much colder aloft":     fittedSnowRatio(24, aloftHour{-8, 10}),
		"windier":               fittedSnowRatio(24, aloftHour{12, 60}),
	} {
		if lower >= base {
			t.Errorf("%s: ratio = %.2f, want under %.2f", name, lower, base)
		}
	}
	// Outside the temperatures aloft in the fit the ratio stays at the end's.
	if got, want := fittedSnowRatio(10, aloftHour{-40, 10}), fittedSnowRatio(10, aloftHour{-10, 10}); got != want {
		t.Errorf("ratio at -40°F aloft = %v, want -10°F's %v", got, want)
	}
	// No jump at 28°F, where the fit ends.
	if a, b := fittedSnowRatio(27.99, aloftHour{20, 10}), fittedSnowRatio(28.01, aloftHour{20, 10}); math.Abs(a-b) > 0.02 {
		t.Errorf("ratio jumps from %v to %v at 28°F", a, b)
	}
}
