package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The measured snow at the made-up stations. Every value is a function of its date alone, so any range agrees
// with any other, with the past forecasts and across restarts.

const (
	mmPerInch = 25.4
	cmPerInch = 2.54
)

// weekOfWater is a week's daily precipitation, in inches: a storm, then dry days.
var weekOfWater = [7]float64{0.55, 0.4, 0.1, 0, 0, 0.25, 0}

const waterPerWeek = 1.3

// dayNumber counts days, in whatever zone d is in.
func dayNumber(d time.Time) int {
	return int(time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// dailyWater is a day's precipitation in inches.
func dailyWater(d time.Time) float64 { return weekOfWater[dayNumber(d)%7] }

// waterSince is the precipitation from first through d, in inches.
func waterSince(first, d time.Time) float64 {
	from, to := dayNumber(first), dayNumber(d)
	if to < from {
		return 0
	}
	days := to - from + 1
	total := float64(days/7) * waterPerWeek
	for i := range days % 7 {
		total += weekOfWater[(from+i)%7]
	}
	return total
}

// snowWater is the water in the snow on a day, in inches, before a season's own size: it builds from October
// 15 to April 20 and is gone 50 days later.
func snowWater(d time.Time) float64 {
	year := d.Year()
	if d.Month() < time.July {
		year--
	}
	first := time.Date(year, time.October, 15, 0, 0, 0, 0, time.UTC)
	peak := time.Date(year+1, time.April, 20, 0, 0, 0, 0, time.UTC)
	if melted := dayNumber(d) - dayNumber(peak); melted > 0 {
		return max(0, 1-float64(melted)/50) * waterSince(first, peak)
	}
	return waterSince(first, d)
}

// seasonSize makes winters differ, from 0.7 to 1.3 of the middle one. d's winter ends the year it returns for.
func seasonSize(d time.Time) float64 {
	end := d.Year()
	if d.Month() >= time.October {
		end++
	}
	return 1 + 0.3*wobble(strconv.Itoa(end))
}

func waterOn(d time.Time) float64 { return snowWater(d) * seasonSize(d) }

// snowPerWater is how many inches of snow hold an inch of water on the ground.
const snowPerWater = 3.4

// snotelStations are the SNOTEL stations near the test areas and the benchmark sites of config.yaml.
var snotelStations = []struct {
	number, state, name string
	lat, lon, feet      float64
}{
	{"713", "CO", "Red Mountain Pass", 37.89168, -107.71389, 11060},
	{"538", "CO", "Idarado", 37.93, -107.68, 9800},
	{"335", "CO", "Berthoud Summit", 39.80364, -105.77789, 11300},
	{"672", "WA", "Olallie Meadows", 47.37, -121.44, 4010},
	{"791", "WA", "Stevens Pass", 47.75, -121.09, 3950},
	{"689", "WY", "Phillips Bench", 43.52, -110.91, 8200},
	{"1082", "WY", "Jackson Peak", 43.6, -110.6, 9000},
	{"1308", "UT", "Atwater Plot", 40.59, -111.64, 8750},
	{"766", "UT", "Snowbird", 40.57, -111.66, 9640},
}

// snotelZone is the zone the stations' days are dated in: Pacific Standard Time, all year.
var snotelZone = time.FixedZone("PST", -8*3600)

// snotel is the USDA's AWDB service: the station list and daily data for any range, with normals when asked.
func (a *answers) snotel(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/awdbRestApi/services/v1/stations":
		out := []any{}
		for _, s := range snotelStations {
			out = append(out, map[string]any{
				"stationTriplet": s.number + ":" + s.state + ":SNTL", "stationId": s.number, "stateCode": s.state,
				"networkCode": "SNTL", "name": s.name, "elevation": s.feet, "latitude": s.lat, "longitude": s.lon,
				"dataTimeZone": -8.0, "beginDate": "1979-10-01 00:00", "endDate": "2100-01-01 00:00",
			})
		}
		writeJSON(w, out)
		return true
	case "/awdbRestApi/services/v1/data":
	default:
		return false
	}
	q := r.URL.Query()
	begin, err1 := time.Parse(time.DateOnly, q.Get("beginDate"))
	end, err2 := time.Parse(time.DateOnly, q.Get("endDate"))
	if err1 != nil || err2 != nil {
		return badRequest(w, "beginDate and endDate are YYYY-MM-DD")
	}
	// A station has nothing for days that haven't come.
	local := a.now().In(snotelZone)
	if today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC); end.After(today) {
		end = today
	}
	normals := q.Get("centralTendencyType") == "ALL"
	out := []any{}
	for _, triplet := range list(q.Get("stationTriplets")) {
		elements := []any{}
		for _, element := range list(q.Get("elements")) {
			values, known := snotelValues(element, begin, end, normals)
			if !known {
				return false
			}
			entry := map[string]any{
				"stationElement": map[string]any{"elementCode": element, "durationName": "DAILY", "storedUnitCode": "in"},
				"values":         values,
			}
			if normals {
				peak := map[string]any{"month": 4, "day": 20, "value": round(snowWater(time.Date(2020, time.April, 20, 0, 0, 0, 0, time.UTC)), 1)}
				entry["timingCentralTendencies"] = map[string]any{"medianPeak": peak, "averagePeak": peak}
			}
			elements = append(elements, entry)
		}
		out = append(out, map[string]any{"stationTriplet": triplet, "data": elements})
	}
	writeJSON(w, out)
	return true
}

func snotelValues(element string, begin, end time.Time, normals bool) ([]any, bool) {
	var measure func(d time.Time) float64
	normal := func(time.Time) float64 { return 0 }
	switch element {
	case "WTEQ":
		measure, normal = waterOn, snowWater
	case "SNWD":
		measure = func(d time.Time) float64 { return round(waterOn(d)*snowPerWater, 0) }
		normal = func(d time.Time) float64 { return snowWater(d) * snowPerWater }
	case "PRCP":
		measure = dailyWater
	case "PREC": // builds from October 1
		measure = func(d time.Time) float64 {
			year := d.Year()
			if d.Month() < time.October {
				year--
			}
			return waterSince(time.Date(year, time.October, 1, 0, 0, 0, 0, time.UTC), d)
		}
	case "TOBS":
		measure = func(d time.Time) float64 { return 18 + 8*wobble(d.Format(time.DateOnly)) }
	default:
		return nil, false
	}
	values := []any{}
	for d := begin; !d.After(end); d = d.AddDate(0, 0, 1) {
		v := map[string]any{"date": d.Format(time.DateOnly), "value": round(measure(d), 1)}
		if normals {
			v["median"], v["average"] = round(normal(d), 1), round(normal(d)*1.02, 1)
		}
		values = append(values, v)
	}
	return values, true
}

// bcStationList are British Columbia's snow stations near Rogers Pass and in the south.
var bcStationList = []struct {
	id, name         string
	lat, lon, meters float64
	size             float64 // its snow against the made-up middle station
}{
	{"2A34P", "Glacier NP Rogers Pass Lower", 51.3009, -117.5195, 1330, 0.8},
	{"2A06P", "Mount Revelstoke", 51.04, -118.15, 1850, 1.2},
	{"1A01P", "Yellowhead Lake", 52.86, -118.53, 1847, 0.6},
	{"2B08P", "St. Leon Creek", 50.434172, -117.701214, 1800, 1.1},
	{"2D14P", "Redfish Creek", 49.68, -117.08, 2104, 1.1},
}

// bcStations is the province's map service, which lists the stations.
func (a *answers) bcStations(w http.ResponseWriter, r *http.Request) bool {
	const layer = "WHSE_WATER_MANAGEMENT.SSL_SNOW_ASWS_STNS_SP"
	if r.URL.Path != "/geo/pub/"+layer+"/ows" || r.URL.Query().Get("typeName") != layer {
		return false
	}
	features := []any{}
	for _, s := range bcStationList {
		features = append(features, map[string]any{
			"type":     "Feature",
			"geometry": map[string]any{"type": "Point", "coordinates": []float64{s.lon, s.lat}},
			"properties": map[string]any{"LOCATION_ID": s.id, "LOCATION_NAME": s.name, "ELEVATION": s.meters,
				"STATUS": "Active", "LATITUDE": s.lat, "LONGITUDE": s.lon},
		})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
	return true
}

// bcFirstYear is the archives' first season.
const bcFirstYear = 1990

// bcReadings is the province's readings files: a DATE(UTC) column, then one column a station.
func (a *answers) bcReadings(w http.ResponseWriter, r *http.Request) bool {
	file, ok := strings.CutPrefix(r.URL.Path, "/wsd/data_searches/snow/asws/data/")
	if !ok {
		return false
	}
	now := a.now().UTC().Truncate(time.Hour)
	season := time.Date(now.Year(), time.October, 1, 0, 0, 0, 0, time.UTC)
	if season.After(now) {
		season = season.AddDate(-1, 0, 0)
	}
	archive := time.Date(bcFirstYear, time.October, 1, 0, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	water := func(at time.Time, size float64) string { return whole(waterOn(at) * size * mmPerInch) }
	// The gauge is never emptied here: it rises for as long as the file runs.
	gauge := func(at time.Time, size float64) string {
		return whole(waterSince(season.AddDate(-2, 0, 0), at) * size * mmPerInch)
	}
	switch file {
	case "SW.csv":
		writeCSV(w, season, now, time.Hour, water)
	case "SD.csv":
		writeCSV(w, season, now, time.Hour, func(at time.Time, size float64) string {
			return whole(waterOn(at) * size * snowPerWater * cmPerInch)
		})
	case "PC.csv":
		writeCSV(w, season, now, time.Hour, gauge)
	case "TA.csv":
		writeCSV(w, season, now, time.Hour, func(at time.Time, _ float64) string {
			return strconv.FormatFloat(round(-7+4*wobble(at.Format("2006-01-02T15")), 1), 'f', 1, 64)
		})
	case "SWDaily.csv":
		writeCSV(w, season, now, day, water)
	case "SW_DailyArchive.csv":
		writeCSV(w, archive.Add(16*time.Hour), season.Add(-time.Hour), day, water)
	case "PC_Archive.csv":
		writeCSV(w, season.AddDate(-2, 0, 0).Add(23*time.Hour), season.Add(-time.Hour), day, gauge)
	default:
		return false
	}
	return true
}

func whole(v float64) string { return strconv.FormatFloat(v, 'f', 0, 64) }

func writeCSV(w http.ResponseWriter, first, last time.Time, step time.Duration, value func(at time.Time, size float64) string) {
	w.Header().Set("Content-Type", "text/csv")
	var b strings.Builder
	b.WriteString("DATE(UTC)")
	for _, s := range bcStationList {
		b.WriteString("," + s.id + " " + s.name)
	}
	for at := first; !at.After(last); at = at.Add(step) {
		b.WriteString("\n" + at.Format("2006-01-02 15:04"))
		for _, s := range bcStationList {
			b.WriteString("," + value(at, s.size))
		}
	}
	b.WriteString("\n")
	_, _ = w.Write([]byte(b.String()))
}

// albertaFile is a station's file name; the stations themselves ship with internal/providers/absnow.
var albertaFile = regexp.MustCompile(`^/apps/Basins/data/figures/river/abrivers/envdata/envdata_([0-9]{2}[A-Z]{2}[0-9]{3})_table\.json$`)

// albertaReadings is one Alberta station's last 5 days, hourly, in Mountain Standard Time.
func (a *answers) albertaReadings(w http.ResponseWriter, r *http.Request) bool {
	m := albertaFile.FindStringSubmatch(r.URL.Path)
	if m == nil {
		return false
	}
	now := a.now().In(time.FixedZone("MST", -7*3600)).Truncate(time.Hour)
	const layout = "2006-01-02 15:04:05"
	rows := []any{}
	for at := now.AddDate(0, 0, -5); !at.After(now); at = at.Add(time.Hour) {
		mm := round(waterOn(at)*0.7*mmPerInch, 1)
		rows = append(rows, map[string]any{"values": []any{at.Format(layout), 0.0, round(mm*snowPerWater/10, 0), nil, mm}})
	}
	series := func(n int, name, units string) map[string]any {
		return map[string]any{"ts_data_sequence": n, "parameter_name": name, "ts_units": units}
	}
	writeJSON(w, map[string]any{
		"filecreate_timestamp": now.Format(layout), "station_no": m[1], "station_name": fmt.Sprintf("Made-up station %s", m[1]),
		"ts_metadata": []any{series(1, "PC", "mm"), series(2, "SD", "cm"), series(3, "SW-SS", "mm"), series(4, "SW", "mm")},
		"data":        rows,
	})
	return true
}
