package summary

import (
	"fmt"
	"math"
	"time"

	"medi/internal/types"
	"medi/internal/weather"
)

// weatherSource names where the model data comes from.
const weatherSource = "Open-Meteo"

// mapWeather keeps each model's snow, gusts and wind direction for the given days, from the forecast's
// day totals and its hours in 6-hour blocks. A day the forecast lacks is marked missing.
func mapWeather(f *weather.Forecast, days []string) WeatherSection {
	section := WeatherSection{Source: weatherSource, Days: make([]WeatherDay, 0, len(days))}
	byDate := make(map[string]*weather.DailyForecast, len(f.DailyForecasts))
	for i := range f.DailyForecasts {
		d := &f.DailyForecasts[i]
		byDate[d.Timestamp.Format(time.DateOnly)] = d
	}
	for _, date := range days {
		d, ok := byDate[date]
		if !ok {
			section.Days = append(section.Days, WeatherDay{Date: date, Missing: MissingNoData, Models: []ModelDay{}})
			continue
		}
		section.Days = append(section.Days, mapWeatherDay(date, d))
	}
	return section
}

func mapWeatherDay(date string, d *weather.DailyForecast) WeatherDay {
	day := WeatherDay{Date: date, Models: make([]ModelDay, 0, len(weather.AllModels)), SnowType: d.SnowType()}
	for _, m := range weather.AllModels {
		md := ModelDay{Model: m.Name, Partial: d.PartialDay[m.ID]}
		if v, ok := d.TotalSnowfall[m.ID]; ok {
			md.SnowIn = round(v.Inches, 10)
		}
		if v, ok := d.MaxWindGusts[m.ID]; ok && v.Mph >= 0 {
			md.MaxGustMph = round(v.Mph, 1)
		}
		if v, ok := d.WindDominantDirection[m.ID]; ok && v.Degrees >= 0 {
			md.WindDirection = &v.Cardinal
		}
		md.Blocks = mapBlocks(m.ID, d.HourlyForecasts)
		if md.SnowIn == nil && md.MaxGustMph == nil && md.WindDirection == nil && !blocksHaveData(md.Blocks) {
			md.Missing = MissingNoData
		}
		day.Models = append(day.Models, md)
	}
	return day
}

// mapBlocks groups a model's hours into blocks starting at 00:00, 06:00, 12:00 and 18:00 local time.
func mapBlocks(model string, hours []weather.HourlyForecast) []Block {
	type acc struct {
		hours     int
		snowHours int
		snow      float64
		gust      float64
		gustHours int
		dirHours  int
		dirX      float64
		dirY      float64
	}
	accs := make([]acc, 24/BlockHours)
	for _, h := range hours {
		i := h.Start.Hour() / BlockHours
		if i < 0 || i >= len(accs) {
			continue
		}
		a := &accs[i]
		a.hours++
		if s, ok := h.Snowfall[model]; ok {
			a.snow += s.Inches
			a.snowHours++
		}
		w, ok := h.Wind[model]
		if !ok {
			continue
		}
		// Gusts of -1 mean the model sent none for the hour.
		if w.Gusts.Mph >= 0 {
			if a.gustHours == 0 || w.Gusts.Mph > a.gust {
				a.gust = w.Gusts.Mph
			}
			a.gustHours++
		}
		if w.Direction.Degrees >= 0 {
			rad := w.Direction.Degrees * math.Pi / 180
			a.dirX += math.Sin(rad)
			a.dirY += math.Cos(rad)
			a.dirHours++
		}
	}
	blocks := make([]Block, 0, len(accs))
	for i, a := range accs {
		if a.hours == 0 {
			continue
		}
		b := Block{Start: fmt.Sprintf("%02d:00", i*BlockHours)}
		if a.snowHours > 0 {
			b.SnowIn = round(a.snow, 10)
		}
		if a.gustHours > 0 {
			b.MaxGustMph = round(a.gust, 1)
		}
		if a.dirHours > 0 {
			b.WindDirection = meanDirection(a.dirX, a.dirY)
		}
		// Only a sum can be too low; a missing gust or direction is already null.
		b.Partial = a.snowHours > 0 && a.snowHours < a.hours
		blocks = append(blocks, b)
	}
	return blocks
}

// meanDirection is the cardinal direction of the summed unit vectors, or nil when they cancel out.
func meanDirection(x, y float64) *string {
	if math.Hypot(x, y) < 1e-6 {
		return nil
	}
	deg := math.Atan2(x, y) * 180 / math.Pi
	if deg < 0 {
		deg += 360
	}
	d := int(math.Round(deg)) % 360
	c := types.NewWindDirection(d).Cardinal
	return &c
}

func blocksHaveData(blocks []Block) bool {
	for _, b := range blocks {
		if b.SnowIn != nil || b.MaxGustMph != nil || b.WindDirection != nil {
			return true
		}
	}
	return false
}

// round rounds v to 1/scale and returns a pointer to it.
func round(v, scale float64) *float64 {
	r := math.Round(v*scale) / scale
	return &r
}
