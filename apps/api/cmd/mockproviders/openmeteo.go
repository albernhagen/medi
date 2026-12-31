package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"medi/internal/providers/openmeteo"
)

// The made-up weather. Every number comes from the point, the day and the model by a fixed rule, so the same
// request gets the same answer. The storm comes on days 2 to 4, counting today as day 1.

const secondsPerDay = 24 * 60 * 60

// dayNumber is a calendar day counted from 1970, whatever the time zone.
func dayNumber(t time.Time) int64 {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Unix() / secondsPerDay
}

// share is a fixed number from 0 up to 1 made from the parts.
func share(parts ...any) float64 {
	h := fnv.New64a()
	_, _ = fmt.Fprint(h, parts...)
	// FNV's low bits vary the most between short inputs.
	return float64(h.Sum64()%10007) / 10007
}

// waterOn is the water that falls at a point on one day, in inches: pastWater behind today, and the storm ahead.
// The storm adds up to about 0.9 inches, near the 10 to 18 inches of snow the made-up texts give the high passes.
func waterOn(lat, lon float64, day, today int64) float64 {
	if day < today {
		return pastWater(lat, lon, day)
	}
	switch day - today {
	case 1:
		return 0.22 * wetness(lat, lon)
	case 2:
		return 0.42 * wetness(lat, lon)
	case 3:
		return 0.26 * wetness(lat, lon)
	case 9:
		return 0.08 * wetness(lat, lon)
	}
	return 0
}

// pastWater is the water that fell on a past day: a storm every week. The snow stations measure it too.
func pastWater(lat, lon float64, day int64) float64 {
	if day%7 != 0 && day%7 != 1 {
		return 0
	}
	return (0.25 + 0.35*share("day", day)) * wetness(lat, lon)
}

// wetness is how much a point gets of every storm, 0.8 to 1.2.
func wetness(lat, lon float64) float64 {
	return 0.8 + 0.4*share("wet", math.Round(lat*10), math.Round(lon*10))
}

// hourWeight spreads a day's water over its hours, more at midday; the 24 weights add up to 1.
func hourWeight(hour int) float64 {
	return (1 - 0.5*math.Cos(2*math.Pi*float64(hour)/24)) / 24
}

// model is how one forecast model differs from the made-up truth.
type model struct {
	// hours is how far ahead the model reaches; later hours are null.
	hours int
	// water multiplies the storm, warmer is added to the temperature in degrees F.
	water, warmer float64
	// noGusts and noFreezingLevel are the columns the real model leaves empty.
	noGusts, noFreezingLevel bool
	// regional models have nothing north of 53 degrees.
	regional bool
}

// models are the forecast models Medi asks for. An empty name is the best match, asked for with no model.
var models = map[string]model{
	"":                     {hours: 16 * 24, water: 1},
	"ncep_nbm_conus":       {hours: 11 * 24, water: 1, noFreezingLevel: true, regional: true},
	"ecmwf_ifs":            {hours: 15 * 24, water: 1.15, warmer: -1, noFreezingLevel: true},
	"ecmwf_aifs025_single": {hours: 15 * 24, water: 1.05, warmer: 1, noGusts: true, noFreezingLevel: true},
	"gfs_seamless":         {hours: 16 * 24, water: 0.8, warmer: 2},
	"gfs_global":           {hours: 16 * 24, water: 0.8, warmer: 2}, // asked for the upper air
	"ncep_aigfs025":        {hours: 16 * 24, water: 0.9, warmer: 1, noGusts: true, noFreezingLevel: true},
	"gem_seamless":         {hours: 10 * 24, water: 1.3, warmer: -2, noFreezingLevel: true},
	"icon_seamless":        {hours: 174, water: 0.7, warmer: 1},
	"ncep_rrfs_conus":      {hours: 84, water: 1.4, regional: true},
}

// levelMetres is the height of each pressure level the upper air is asked at, in the standard atmosphere.
var levelMetres = map[string]float64{"850hPa": 1457, "800hPa": 1949, "750hPa": 2466, "700hPa": 3012, "650hPa": 3591}

// ensembleModel is one ensemble: its key in the answer, which differs from its name in the request, and its
// numbered members beside the control run.
type ensembleModel struct {
	key     string
	members int
	hours   int
	noGusts bool
}

var ensembleModels = map[string]ensembleModel{
	"gfs_seamless":   {key: openmeteo.EnsembleKeyGFS, members: 30, hours: 16 * 24},
	"ecmwf_ifs025":   {key: openmeteo.EnsembleKeyECMWF, members: 50, hours: 15 * 24},
	"gem_global":     {key: openmeteo.EnsembleKeyGEM, members: 20, hours: 16 * 24, noGusts: true},
	"ecmwf_aifs025":  {key: openmeteo.EnsembleKeyECMWFAI, members: 50, hours: 15 * 24, noGusts: true},
	"ncep_aigefs025": {key: openmeteo.EnsembleKeyGFSAI, members: 30, hours: 16 * 24, noGusts: true},
}

// units are the only units the stand-in answers in, by the request parameter that asks for them.
var units = map[string]string{"temperature_unit": "fahrenheit", "wind_speed_unit": "mph", "precipitation_unit": "inch"}

// unitOf is the parameter a variable's unit comes from, by the variable's first word.
var unitOf = map[string]string{
	"temperature": "temperature_unit", "apparent": "temperature_unit", "wind": "wind_speed_unit",
	"rain": "precipitation_unit", "snowfall": "precipitation_unit", "precipitation": "precipitation_unit", "snow": "precipitation_unit",
}

// weatherAsk is one Open-Meteo request, read.
type weatherAsk struct {
	lat, lon, metres float64
	loc              *time.Location
	zone             string
	now              time.Time
	today            int64
	first            time.Time
	days             int
}

func (p *proxy) readWeatherAsk(r *http.Request) (weatherAsk, error) {
	q := r.URL.Query()
	a := weatherAsk{zone: q.Get("timezone"), now: p.now()}
	var err error
	if a.lat, a.lon, err = point(r, "latitude", "longitude"); err != nil {
		return a, err
	}
	a.metres = feetAt(a.lat, a.lon) / feetPerMetre
	if q.Has("elevation") {
		if a.metres, err = strconv.ParseFloat(q.Get("elevation"), 64); err != nil {
			return a, err
		}
	}
	if a.zone == "auto" {
		near, _ := nearestPlace(a.lat, a.lon)
		a.zone = near.zone
	}
	if a.zone == "" {
		a.zone = "GMT"
	}
	if a.loc, err = time.LoadLocation(a.zone); err != nil {
		return a, err
	}
	local := a.now.In(a.loc)
	a.today = dayNumber(local)
	a.first, a.days = time.Unix(a.today*secondsPerDay, 0).UTC(), 7
	if q.Has("start_date") {
		start, err1 := time.Parse(time.DateOnly, q.Get("start_date"))
		end, err2 := time.Parse(time.DateOnly, q.Get("end_date"))
		if err1 != nil || err2 != nil {
			return a, fmt.Errorf("start_date and end_date must be days")
		}
		a.first, a.days = start, int(end.Sub(start).Hours()/24)+1
	} else if q.Has("forecast_days") {
		if a.days, err = strconv.Atoi(q.Get("forecast_days")); err != nil {
			return a, err
		}
	}
	if a.days < 1 || a.days > 100 {
		return a, fmt.Errorf("%d days is not 1 to 100", a.days)
	}
	return a, nil
}

// times are the answer's hours: 24 a day, in the zone's own time with no offset, as Open-Meteo sends them.
func (a weatherAsk) times() []string {
	out := make([]string, 0, a.days*24)
	for h := range a.days * 24 {
		out = append(out, a.first.Add(time.Duration(h)*time.Hour).Format("2006-01-02T15:04"))
	}
	return out
}

// answer is the part every weather answer has.
func (a weatherAsk) answer(hourly map[string]any) map[string]any {
	_, offset := a.now.In(a.loc).Zone()
	return map[string]any{
		"latitude": a.lat, "longitude": a.lon, "elevation": a.metres, "generationtime_ms": 1,
		"timezone": a.zone, "utc_offset_seconds": offset, "hourly": hourly,
	}
}

func list(q url.Values, name string) []string {
	if q.Get(name) == "" {
		return nil
	}
	return strings.Split(q.Get(name), ",")
}

// checkUnits returns the first variable asked for in a unit the stand-in doesn't have, or "".
func checkUnits(q url.Values, variables []string) string {
	for _, v := range variables {
		parameter := unitOf[strings.Split(v, "_")[0]]
		if v == "precipitation_probability" || strings.HasPrefix(v, "wind_direction") || parameter == "" {
			continue
		}
		if q.Get(parameter) != units[parameter] {
			return v + " in " + strconv.Quote(q.Get(parameter))
		}
	}
	return ""
}

// forecast answers the forecast, conditions and previous runs requests.
func (p *proxy) forecast(w http.ResponseWriter, r *http.Request) {
	ask, err := p.readWeatherAsk(r)
	if err != nil {
		badRequest(w, err)
		return
	}
	q := r.URL.Query()
	variables, names := list(q, "hourly"), list(q, "models")
	if bad := checkUnits(q, variables); bad != "" {
		p.unknown(w, r, bad)
		return
	}
	// With several models each column's name ends in its model.
	suffixed := len(names) > 1
	if len(names) == 0 {
		names = []string{""}
	}
	hourly := map[string]any{"time": ask.times()}
	for _, name := range names {
		m, ok := models[name]
		if !ok {
			p.unknown(w, r, "model "+name)
			return
		}
		for _, variable := range variables {
			column, ok := ask.column(variable, name, m)
			if !ok {
				p.unknown(w, r, "variable "+variable)
				return
			}
			key := variable
			if suffixed {
				key += "_" + name
			}
			hourly[key] = column
		}
	}
	out := ask.answer(hourly)
	if daily := list(q, "daily"); len(daily) > 0 {
		sun := map[string]any{"time": []string{}, "sunrise": []string{}, "sunset": []string{}}
		for d := range ask.days {
			date := ask.first.AddDate(0, 0, d).Format(time.DateOnly)
			for key, hour := range map[string]string{"time": "", "sunrise": "T07:20", "sunset": "T17:05"} {
				sun[key] = append(sun[key].([]string), date+hour)
			}
		}
		for _, variable := range daily {
			if sun[variable] == nil {
				p.unknown(w, r, "daily variable "+variable)
				return
			}
		}
		out["daily"] = sun
	}
	writeJSON(w, out)
}

// column makes one variable's hours for one model. ok is false for a variable it doesn't know.
func (a weatherAsk) column(variable, name string, m model) (column []*float64, ok bool) {
	column = make([]*float64, a.days*24)
	first := dayNumber(a.first)
	for h := range column {
		day, hour := first+int64(h/24), h%24
		v, ok := a.value(variable, m, day, hour)
		if !ok {
			return nil, false
		}
		ahead := (day-a.today)*24 + int64(hour)
		empty := ahead >= int64(m.hours) || (m.regional && a.lat > 53) ||
			(m.noGusts && variable == "wind_gusts_10m") || (m.noFreezingLevel && variable == "freezing_level_height")
		if !empty {
			column[h] = rounded(v, digits(variable))
		}
	}
	return column, true
}

// digits is how many decimals a variable has. Open-Meteo sends percentages, directions and codes as whole numbers.
func digits(variable string) int {
	for _, whole := range []string{"cloud_cover", "wind_direction", "relative_humidity", "precipitation_probability", "weather_code", "is_day"} {
		if strings.HasPrefix(variable, whole) {
			return 0
		}
	}
	return 3
}

func rounded(v float64, digits int) *float64 {
	scale := math.Pow(10, float64(digits))
	v = math.Round(v*scale) / scale
	return &v
}

// snowRatio is the inches of snow an inch of water makes at a temperature in degrees F.
func snowRatio(tempF float64) float64 { return math.Min(18, math.Max(8, 8+(32-tempF)*0.5)) }

// value makes one variable at one hour of one day. ok is false for a variable it doesn't know.
func (a weatherAsk) value(variable string, m model, day int64, hour int) (v float64, ok bool) {
	// At a pressure level the air is the same made-up air, at the level's height instead of the point's.
	for prefix, surface := range map[string]string{"temperature_": "temperature_2m", "wind_speed_": "wind_speed_10m"} {
		level, _ := strings.CutPrefix(variable, prefix)
		if metres, found := levelMetres[level]; found {
			a.metres = metres
			return a.value(surface, m, day, hour)
		}
	}
	truth := waterOn(a.lat, a.lon, day, a.today)
	water := truth * m.water * hourWeight(hour)
	storm := math.Min(1, truth/0.25)
	seaLevel := 41 + m.warmer - 5*storm + 6*math.Sin(2*math.Pi*float64(hour-9)/24)
	temp := seaLevel - a.metres*feetPerMetre*0.0021
	snowing := temp <= 34
	wind := 8 + 14*storm + 4*math.Sin(2*math.Pi*float64(hour-8)/24) + a.metres/1000*2
	switch variable {
	case "temperature_2m":
		return temp, true
	case "apparent_temperature":
		return temp - wind*0.6, true
	case "relative_humidity_2m":
		return 45 + 45*storm, true
	case "precipitation":
		return water, true
	case "rain":
		if snowing {
			return 0, true
		}
		return water, true
	case "snowfall":
		if !snowing {
			return 0, true
		}
		return water * snowRatio(temp), true
	case "snow_depth": // in feet
		return math.Max(0, (a.metres*feetPerMetre-2000)/2500) + 0.5*storm, true
	case "wind_speed_10m":
		return wind, true
	case "wind_gusts_10m":
		return wind * 1.7, true
	case "wind_direction_10m":
		return 240 + 40*storm, true
	case "freezing_level_height": // in feet
		return math.Max(0, (seaLevel-32)/0.0021), true
	case "cloud_cover", "cloud_cover_mid":
		return 20 + 78*storm, true
	case "cloud_cover_low":
		return 5 + 85*storm, true
	case "cloud_cover_high":
		return 30 + 60*storm, true
	case "precipitation_probability":
		return 5 + 85*storm, true
	case "visibility": // in feet
		return 52800 - 48000*storm, true
	case "weather_code": // 75 is heavy snow, 63 rain, 2 partly cloudy
		switch {
		case truth == 0:
			return 2, true
		case snowing:
			return 75, true
		}
		return 63, true
	case "is_day":
		if hour >= 7 && hour < 17 {
			return 1, true
		}
		return 0, true
	}
	// precipitation_previous_day1 is what the model forecast for the hour 1 day before it: worse each day.
	if lead, found := strings.CutPrefix(variable, "precipitation_previous_day"); found {
		n, err := strconv.Atoi(lead)
		if err != nil || n < 1 || n > 7 {
			return 0, false
		}
		return water * (1 + 0.08*float64(n)*(share("lead", day, n)*2-1)), true
	}
	return 0, false
}

// ensemble answers one ensemble request: the control run and each numbered member of every model.
func (p *proxy) ensemble(w http.ResponseWriter, r *http.Request) {
	ask, err := p.readWeatherAsk(r)
	if err != nil {
		badRequest(w, err)
		return
	}
	q := r.URL.Query()
	variables := list(q, "hourly")
	if bad := checkUnits(q, variables); bad != "" {
		p.unknown(w, r, bad)
		return
	}
	hourly := map[string]any{"time": ask.times()}
	for _, name := range list(q, "models") {
		m, ok := ensembleModels[name]
		if !ok {
			p.unknown(w, r, "ensemble model "+name)
			return
		}
		for member := range m.members + 1 {
			// From nearly nothing to well over the storm, so that the chances are neither 0 nor 100%.
			as := model{hours: m.hours, water: 0.3 + 1.5*share("member", m.key, member), noGusts: m.noGusts}
			for _, variable := range variables {
				column, ok := ask.column(variable, name, as)
				if !ok {
					p.unknown(w, r, "variable "+variable)
					return
				}
				key := variable
				if member > 0 {
					key += fmt.Sprintf("_member%02d", member)
				}
				hourly[key+"_"+m.key] = column
			}
		}
	}
	writeJSON(w, ask.answer(hourly))
}
