package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	feetPerMeter = 3.28084
	hourLayout   = "2006-01-02T15:04"
	// maxForecastDays and maxSpanDays bound one answer: more is a mistake in the caller.
	maxForecastDays = 16
	maxSpanDays     = 400
)

// weatherModel is how one model's made-up answer differs from the others.
type weatherModel struct {
	// hours is how far ahead it has values; the rest are null.
	hours int
	// wet multiplies its precipitation, warm is added to its temperature in degrees F.
	wet, warm float64
	// regional models have no value north of 50 degrees.
	regional bool
	// lacks are the variables it never sends, as in the recorded forecast.
	lacks string
}

// weatherModels are the forecast's models by request name. How long each runs and what it lacks follow
// internal/weather/testdata/openmeteo_forecast_response.json.
var weatherModels = map[string]weatherModel{
	"ncep_nbm_conus":       {hours: 264, wet: 1.05, warm: 0, regional: true, lacks: "freezing_level_height snow_depth"},
	"ecmwf_ifs":            {hours: 354, wet: 1.0, warm: -0.5, lacks: "freezing_level_height"},
	"ecmwf_aifs025_single": {hours: 360, wet: 0.85, warm: 0.5, lacks: "wind_gusts_10m freezing_level_height snow_depth"},
	"gfs_seamless":         {hours: 384, wet: 1.3, warm: 1},
	"ncep_aigfs025":        {hours: 384, wet: 1.15, warm: 1, lacks: "wind_gusts_10m freezing_level_height"},
	"gem_seamless":         {hours: 240, wet: 0.75, warm: -1.5, lacks: "freezing_level_height"},
	"icon_seamless":        {hours: 174, wet: 0.9, warm: -1},
	"ncep_rrfs_conus":      {hours: 84, wet: 1.45, warm: 0, regional: true, lacks: "freezing_level_height snow_depth"},
}

// bestMatch is what a request with no models gets.
var bestMatch = weatherModel{hours: 384, wet: 1}

// ensembleModel is one ensemble. key is its name in the answer, which differs from the request's (see
// internal/providers/openmeteo/ensemble.go).
type ensembleModel struct {
	key     string
	members int // besides the control run
	weatherModel
}

var ensembleModels = map[string]ensembleModel{
	"gfs_seamless":   {"ncep_gefs_seamless", 30, weatherModel{hours: 384, wet: 1.25}},
	"ecmwf_ifs025":   {"ecmwf_ifs025_ensemble", 50, weatherModel{hours: 354, wet: 1.0}},
	"gem_global":     {"gem_global_ensemble", 20, weatherModel{hours: 300, wet: 0.8, lacks: "wind_gusts_10m"}},
	"ecmwf_aifs025":  {"ecmwf_aifs025_ensemble", 50, weatherModel{hours: 360, wet: 0.9, lacks: "wind_gusts_10m"}},
	"ncep_aigefs025": {"ncep_aigefs025", 30, weatherModel{hours: 384, wet: 1.1, lacks: "wind_gusts_10m"}},
}

// openMeteo answers the forecast, conditions, elevation, ensemble and previous runs requests, from the
// variables, models, days and time zone each one asks for.
func (a *answers) openMeteo(w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()
	lat, lon, ok := queryPoint(r, "latitude", "longitude")
	if !ok {
		return badRequest(w, "latitude and longitude are missing or out of range")
	}
	ground := elevationFeet(lat, lon) / feetPerMeter
	if r.URL.Path == "/v1/elevation" {
		writeJSON(w, map[string]any{"elevation": []float64{round(ground, 0)}})
		return true
	}
	if r.URL.Path != "/v1/forecast" && r.URL.Path != "/v1/ensemble" {
		return false
	}
	if meters, err := strconv.ParseFloat(q.Get("elevation"), 64); err == nil {
		ground = meters
	}
	zone := q.Get("timezone")
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return badRequest(w, "unknown timezone "+zone)
	}
	now := a.now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	first, days, err := span(q.Get("start_date"), q.Get("end_date"), q.Get("forecast_days"), today)
	if err != nil {
		return badRequest(w, err.Error())
	}
	sky := sky{lat: lat, feet: ground * feetPerMeter, today: today, metric: q.Get("temperature_unit") != "fahrenheit"}

	hours := make([]time.Time, days*24)
	times := make([]string, len(hours))
	for i := range hours {
		// Local clock times, one row an hour, as Open-Meteo sends them.
		hours[i] = first.Add(time.Duration(i) * time.Hour)
		times[i] = hours[i].Format(hourLayout)
	}
	hourly := map[string]any{"time": times}
	ensemble := r.URL.Path == "/v1/ensemble"
	for _, variable := range list(q.Get("hourly")) {
		if !sky.knows(variable) {
			// A variable the stand-in doesn't make would otherwise read as a model with no values.
			return false
		}
		if ensemble {
			if !ensembleColumns(hourly, variable, list(q.Get("models")), sky, hours) {
				return false
			}
			continue
		}
		models := list(q.Get("models"))
		if len(models) == 0 {
			hourly[variable] = sky.column(variable, bestMatch, 1, hours)
		}
		for _, name := range models {
			model, known := weatherModels[name]
			if !known {
				return false
			}
			hourly[variable+"_"+name] = sky.column(variable, model, 1, hours)
		}
	}
	_, offset := now.Zone()
	out := map[string]any{
		"latitude": lat, "longitude": lon, "generationtime_ms": 1.0, "elevation": round(ground, 0),
		"utc_offset_seconds": offset, "timezone": zone, "timezone_abbreviation": now.Format("MST"), "hourly": hourly,
	}
	if daily := list(q.Get("daily")); len(daily) > 0 {
		columns := map[string]any{}
		for _, variable := range daily {
			clock, known := map[string]string{"sunrise": "T07:25", "sunset": "T16:55"}[variable]
			if !known {
				return false
			}
			dates, values := make([]string, days), make([]string, days)
			for i := range dates {
				dates[i] = first.AddDate(0, 0, i).Format(time.DateOnly)
				values[i] = dates[i] + clock
			}
			columns["time"], columns[variable] = dates, values
		}
		out["daily"] = columns
	}
	writeJSON(w, out)
	return true
}

// ensembleColumns adds each model's control run and members. false means an unknown model.
func ensembleColumns(hourly map[string]any, variable string, models []string, sky sky, hours []time.Time) bool {
	for _, name := range models {
		model, known := ensembleModels[name]
		if !known {
			return false
		}
		hourly[variable+"_"+model.key] = sky.column(variable, model.weatherModel, 1, hours)
		for n := 1; n <= model.members; n++ {
			// From half to one and a half times the control run, in no order.
			spread := 0.5 + float64(n*7%model.members)/float64(model.members-1)
			hourly[fmt.Sprintf("%s_member%02d_%s", variable, n, model.key)] = sky.column(variable, model.weatherModel, spread, hours)
		}
	}
	return true
}

// span reads the asked days: start_date to end_date, or forecast_days from today.
func span(start, end, count string, today time.Time) (time.Time, int, error) {
	if start != "" {
		first, err1 := time.Parse(time.DateOnly, start)
		last, err2 := time.Parse(time.DateOnly, end)
		days := int(last.Sub(first).Hours()/24) + 1
		if err1 != nil || err2 != nil || days < 1 || days > maxSpanDays {
			return time.Time{}, 0, fmt.Errorf("bad dates %q to %q", start, end)
		}
		return first, days, nil
	}
	days, err := strconv.Atoi(count)
	if err != nil || days < 1 || days > maxForecastDays {
		return time.Time{}, 0, fmt.Errorf("bad forecast_days %q", count)
	}
	return today, days, nil
}

func list(csv string) []string {
	return strings.FieldsFunc(csv, func(r rune) bool { return r == ',' })
}

// sky is the made-up weather at one point.
type sky struct {
	lat, feet float64
	today     time.Time // the point's date, as midnight UTC
	metric    bool      // temperatures in Celsius; every caller asks for the other units in US ones
}

// hourlyVariables are the variables sky makes. true means whole numbers.
var hourlyVariables = map[string]bool{
	"temperature_2m": false, "apparent_temperature": false, "precipitation": false, "rain": false, "snowfall": false,
	"wind_speed_10m": false, "wind_gusts_10m": false, "wind_direction_10m": true, "freezing_level_height": false,
	"cloud_cover": true, "cloud_cover_low": true, "cloud_cover_mid": true, "cloud_cover_high": true, "snow_depth": false,
	"relative_humidity_2m": true, "precipitation_probability": true, "visibility": false, "weather_code": true, "is_day": true,
}

const previousDay = "precipitation_previous_day"

func (s sky) knows(variable string) bool {
	_, known := hourlyVariables[variable]
	return known || strings.HasPrefix(variable, previousDay)
}

// column is one variable's values, null where the model has none.
func (s sky) column(variable string, m weatherModel, spread float64, hours []time.Time) []*float64 {
	out := make([]*float64, len(hours))
	previous := strings.HasPrefix(variable, previousDay)
	if (m.regional && s.lat > 50) || strings.Contains(" "+m.lacks+" ", " "+variable+" ") {
		return out
	}
	for i, at := range hours {
		if !previous && int(at.Sub(s.today).Hours()) >= m.hours {
			break
		}
		v := s.value(variable, m, spread, at)
		if hourlyVariables[variable] {
			v = math.Round(v)
		} else {
			v = round(v, 3)
		}
		out[i] = &v
	}
	return out
}

// storm is how hard it is storming, 0 to 1: one storm from the evening of day 2 through day 4, strongest on
// day 3.
func (s sky) storm(at time.Time) float64 {
	const begins, ends = 30.0, 96.0 // hours from today's midnight
	h := at.Sub(s.today).Hours()
	if h < begins || h > ends {
		return 0
	}
	return math.Sin(math.Pi * (h - begins) / (ends - begins))
}

// water is an hour's precipitation in inches, before a model's own bias.
func (s sky) water(at time.Time) float64 {
	if at.Before(s.today) {
		// A past hour: what the made-up stations measured that day, spread over it.
		return dailyWater(at) / 24
	}
	return 0.045 * s.storm(at)
}

func (s sky) temperature(m weatherModel, at time.Time) float64 {
	day := 6 * math.Sin(2*math.Pi*(float64(at.Hour())-9)/24)
	return 58 - s.feet*0.0033 - (s.lat-38)*1.2 + day - 7*s.storm(at) + m.warm
}

func (s sky) value(variable string, m weatherModel, spread float64, at time.Time) float64 {
	storm, temperature := s.storm(at), s.temperature(m, at)
	water := s.water(at) * m.wet * spread
	snows := temperature < 34
	if ahead, ok := strings.CutPrefix(variable, previousDay); ok {
		// A forecast made more days before is a little further off, wet some days and dry others.
		days, _ := strconv.ParseFloat(ahead, 64)
		return s.water(at) * m.wet * (1 + 0.08*days*wobble(at.Format(time.DateOnly)))
	}
	switch variable {
	case "temperature_2m":
		return s.degrees(temperature)
	case "apparent_temperature":
		return s.degrees(temperature - 6 - 8*storm)
	case "precipitation":
		return water
	case "rain":
		if snows {
			return 0
		}
		return water
	case "snowfall":
		if !snows {
			return 0
		}
		return water * 7 // Open-Meteo's own fixed ratio
	case "wind_speed_10m":
		return 6 + 16*storm*spread + 2*wobble(at.Format(hourLayout))
	case "wind_gusts_10m":
		return 14 + 32*storm*spread + 3*wobble(at.Format(hourLayout))
	case "wind_direction_10m":
		return 235 + 50*storm
	case "freezing_level_height":
		return max(0, s.feet+(temperature-32)*300)
	case "cloud_cover", "cloud_cover_mid":
		return 25 + 75*storm
	case "cloud_cover_low":
		return 10 + 85*storm
	case "cloud_cover_high":
		return 40
	case "snow_depth": // feet
		return 4.2 + 1.5*storm
	case "relative_humidity_2m":
		return 55 + 40*storm
	case "precipitation_probability":
		return 5 + 90*storm
	case "visibility": // feet
		return 80000 - 75000*storm
	case "weather_code":
		switch {
		case storm > 0.6:
			return 75
		case storm > 0:
			return 71
		}
		return 2
	default: // is_day
		if at.Hour() >= 8 && at.Hour() < 17 {
			return 1
		}
		return 0
	}
}

func (s sky) degrees(f float64) float64 {
	if s.metric {
		return (f - 32) * 5 / 9
	}
	return f
}

// wobble is a number from -1 to 1 that is always the same for the same key.
func wobble(key string) float64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return float64(h.Sum32()%2001)/1000 - 1
}
