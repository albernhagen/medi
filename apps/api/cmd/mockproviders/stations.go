package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"medi/internal/mockseason"
)

// station is one snow station: a real name, number and position, with made-up readings.
type station struct {
	id, name, state, county string
	lat, lon, feet          float64
}

var snotelStationList = []station{
	{"713", "Red Mountain Pass", "CO", "Ouray", 37.89168, -107.71389, 11060},
	{"538", "Idarado", "CO", "Ouray", 37.93, -107.68, 9800},
	{"629", "Mineral Creek", "CO", "San Juan", 37.85, -107.73, 10040},
	{"632", "Molas Lake", "CO", "San Juan", 37.75, -107.69, 10500},
	{"586", "Lizard Head Pass", "CO", "San Miguel", 37.8, -107.92, 10200},
	{"335", "Berthoud Summit", "CO", "Grand", 39.80364, -105.77786, 11300},
	{"505", "Grizzly Peak", "CO", "Summit", 39.64633, -105.86974, 11100},
	{"672", "Olallie Meadows", "WA", "King", 47.37417, -121.44233, 4010},
	{"791", "Stevens Pass", "WA", "Chelan", 47.74607, -121.09288, 3940},
	{"689", "Phillips Bench", "WY", "Teton", 43.51949, -110.91097, 8200},
	{"1082", "Grand Targhee", "WY", "Teton", 43.77933, -110.92794, 9260},
	{"766", "Snowbird", "UT", "Salt Lake", 40.56914, -111.65853, 9177},
	{"1308", "Atwater", "UT", "Salt Lake", 40.59124, -111.63775, 8750},
}

var bcStationList = []station{
	{"2A34P", "Glacier NP Rogers Pass Lower", "BC", "", 51.3015, -117.5160, 4364},
	{"2A06P", "Mount Revelstoke", "BC", "", 51.0370, -118.1440, 6070},
	{"2B08P", "St. Leon Creek", "BC", "", 50.4342, -117.7012, 5906},
	{"1A01P", "Yellowhead Lake", "BC", "", 52.8600, -118.5300, 6060},
}

// reading is one station's made-up day, in inches and degrees F. Fields are named by SNOTEL's element codes.
type reading struct {
	date time.Time
	// prcp is the day's water, prec the water year's so far, wteq the snow's water and snwd its depth.
	prcp, prec, wteq, snwd float64
	tmax, tmin             float64
}

const (
	// settledDensity is the inches of water in an inch of old snow, and freshRatio the inches of new snow an inch
	// of water makes. New snow settles to old over some days.
	settledDensity = 0.28
	freshRatio     = 11
)

// season makes one station's days of the water year that starts on start, to its end or last. The storms and the
// temperatures are mockseason's, which the stored history follows too.
func (s station) season(start, last time.Time) []reading {
	var out []reading
	// fluff is how much deeper the snow is than settled snow with the same water.
	var prec, wteq, fluff float64
	year := 0.75 + 0.5*mockseason.Share("year", start.Year(), s.id)
	for day := start; day.Before(start.AddDate(1, 0, 0)) && !day.After(last); day = day.AddDate(0, 0, 1) {
		water := math.Round(year*mockseason.Water(s.lat, s.lon, day)*10) / 10
		prec += water
		high, low := mockseason.Temperatures(s.lat, s.feet, day)
		fluff *= 0.6
		switch since := day.Sub(start).Hours() / 24; {
		case since > 200: // the snow melts from late April
			wteq = math.Max(0, wteq-0.6)
		case since > 15:
			wteq += water
			fluff += water * (freshRatio - 1/settledDensity)
		}
		out = append(out, reading{
			date: day, prcp: water, prec: prec, wteq: wteq, snwd: math.Round(wteq/settledDensity + fluff), tmax: math.Round(high), tmin: math.Round(low),
		})
	}
	return out
}

// between makes a station's days from begin to end, both included, and never past today.
func (s station) between(begin, end, today time.Time) []reading {
	if end.After(today) {
		end = today
	}
	var out []reading
	for start := mockseason.SeasonStart(begin); !start.After(end); start = start.AddDate(1, 0, 0) {
		for _, r := range s.season(start, end) {
			if !r.date.Before(begin) {
				out = append(out, r)
			}
		}
	}
	return out
}

// element returns the value of one SNOTEL element. ok is false for one it doesn't know.
func (r reading) element(code string) (v float64, ok bool) {
	switch code {
	case "WTEQ":
		return r.wteq, true
	case "SNWD":
		return r.snwd, true
	case "PRCP":
		return r.prcp, true
	case "PREC":
		return r.prec, true
	case "TMAX":
		return r.tmax, true
	case "TMIN":
		return r.tmin, true
	case "TOBS":
		return r.tmin + 3, true
	}
	return 0, false
}

func (s station) triplet() string { return s.id + ":" + s.state + ":SNTL" }

func (p *proxy) snotelStations(w http.ResponseWriter, _ *http.Request) {
	out := make([]map[string]any, 0, len(snotelStationList))
	for _, s := range snotelStationList {
		out = append(out, map[string]any{
			"stationTriplet": s.triplet(), "stationId": s.id, "stateCode": s.state, "networkCode": "SNTL", "name": s.name,
			"countyName": s.county, "elevation": s.feet, "latitude": s.lat, "longitude": s.lon, "dataTimeZone": -8,
			"beginDate": "1979-10-01 00:00", "endDate": "2100-01-01 00:00",
		})
	}
	writeJSON(w, out)
}

// usual is a station's normal season: each day from October 1 the average of ten made-up seasons.
func (s station) usual(code string) []float64 {
	const seasons = 10
	out := make([]float64, 365)
	for n := range seasons {
		start := time.Date(2001+n, time.October, 1, 0, 0, 0, 0, time.UTC)
		days := s.season(start, start.AddDate(1, 0, 0))
		for i := range out {
			v, _ := days[i].element(code)
			out[i] += v / seasons
		}
	}
	return out
}

// snotelData answers for the stations, elements and days asked for, with normals when the request wants them.
func (p *proxy) snotelData(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	begin, err := time.Parse(time.DateOnly, q.Get("beginDate"))
	if err != nil {
		badRequest(w, err)
		return
	}
	end, err := time.Parse(time.DateOnly, q.Get("endDate"))
	if err != nil {
		badRequest(w, err)
		return
	}
	if oldest := time.Date(1979, time.October, 1, 0, 0, 0, 0, time.UTC); begin.Before(oldest) {
		begin = oldest
	}
	if d := q.Get("duration"); d != "DAILY" {
		p.unknown(w, r, "duration "+d)
		return
	}
	// The stations' days are dated in UTC-8.
	local := p.now().Add(-8 * time.Hour).UTC()
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	withNormals := q.Get("centralTendencyType") != ""
	out := []map[string]any{}
	for _, triplet := range list(q, "stationTriplets") {
		var s station
		for _, known := range snotelStationList {
			if known.triplet() == triplet {
				s = known
			}
		}
		if s.id == "" {
			continue // as the real service does for a station it doesn't have
		}
		days := s.between(begin, end, today)
		data := []map[string]any{}
		for _, code := range list(q, "elements") {
			if _, ok := (reading{}).element(code); !ok {
				p.unknown(w, r, "element "+code)
				return
			}
			var usual []float64
			if withNormals {
				usual = s.usual(code)
			}
			normal := func(day time.Time) float64 {
				since := int(day.Sub(mockseason.SeasonStart(day)).Hours() / 24)
				return math.Round(usual[min(since, len(usual)-1)]*10) / 10
			}
			values := make([]map[string]any, 0, len(days))
			for _, day := range days {
				v, _ := day.element(code)
				value := map[string]any{"date": day.date.Format(time.DateOnly), "value": math.Round(v*10) / 10}
				if withNormals {
					value["median"], value["average"] = normal(day.date), normal(day.date)
				}
				values = append(values, value)
			}
			element := map[string]any{
				"stationElement": map[string]any{"elementCode": code, "durationName": "DAILY", "storedUnitCode": "in"}, "values": values,
			}
			if withNormals && code == "WTEQ" {
				peak := map[string]any{"month": 4, "day": 18, "value": normal(time.Date(today.Year(), time.April, 18, 0, 0, 0, 0, time.UTC))}
				element["timingCentralTendencies"] = map[string]any{"medianPeak": peak, "averagePeak": peak}
			}
			data = append(data, element)
		}
		out = append(out, map[string]any{"stationTriplet": triplet, "data": data})
	}
	writeJSON(w, out)
}

const (
	mmPerInch = 25.4
	cmPerInch = 2.54
)

func (p *proxy) bcStations(w http.ResponseWriter, _ *http.Request) {
	features := make([]map[string]any, 0, len(bcStationList))
	for _, s := range bcStationList {
		features = append(features, map[string]any{
			"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": []float64{s.lon, s.lat}},
			"properties": map[string]any{
				"LOCATION_ID": s.id, "LOCATION_NAME": s.name, "ELEVATION": math.Round(s.feet / feetPerMetre),
				"STATUS": "Active", "LATITUDE": s.lat, "LONGITUDE": s.lon,
			},
		})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
}

// bcFile is one of British Columbia's CSV files.
type bcFile struct {
	// hourly files have a row an hour, the others one a day.
	hourly bool
	// pastSeasons is how many finished water years the file holds; 0 is this season's file.
	pastSeasons int
	value       func(today, before reading, hour int) float64
}

// through is a value part of the way through a day.
func through(before, after float64, hour int) float64 {
	return before + (after-before)*float64(hour)/23
}

func bcWater(today, before reading, hour int) float64 {
	return through(before.wteq, today.wteq, hour) * mmPerInch
}

func bcPrecip(today, before reading, hour int) float64 {
	return through(before.prec, today.prec, hour) * mmPerInch
}

func bcDepth(today, before reading, hour int) float64 {
	return through(before.snwd, today.snwd, hour) * cmPerInch
}

func bcTemperature(today, _ reading, hour int) float64 {
	mean, swing := (today.tmax+today.tmin)/2, (today.tmax-today.tmin)/2
	return (mean + swing*math.Sin(2*math.Pi*float64(hour-17)/24) - 32) * 5 / 9
}

var bcFiles = map[string]bcFile{
	"SW.csv":              {hourly: true, value: bcWater},
	"SD.csv":              {hourly: true, value: bcDepth},
	"PC.csv":              {hourly: true, value: bcPrecip},
	"TA.csv":              {hourly: true, value: bcTemperature},
	"SWDaily.csv":         {value: bcWater},
	"SW_DailyArchive.csv": {pastSeasons: 30, value: bcWater},
	"PC_Archive.csv":      {hourly: true, pastSeasons: 3, value: bcPrecip},
}

// bcReadings writes one CSV file: a time column in UTC, then a column a station.
func (p *proxy) bcReadings(w http.ResponseWriter, r *http.Request) {
	file, ok := bcFiles[r.PathValue("file")]
	if !ok {
		p.unmockedRequest(w, r)
		return
	}
	now := p.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	season := mockseason.SeasonStart(today)
	begin, end := season, today
	if file.pastSeasons > 0 {
		begin, end = season.AddDate(-file.pastSeasons, 0, 0), season.AddDate(0, 0, -1)
	}
	header := []string{"DATE(UTC)"}
	series := make([][]reading, len(bcStationList))
	for i, s := range bcStationList {
		header = append(header, s.id+" "+s.name)
		series[i] = s.between(begin, end, today)
	}
	hours := []int{0}
	if file.hourly {
		hours = make([]int, 24)
		for h := range hours {
			hours[h] = h
		}
	}
	w.Header().Set("Content-Type", "text/csv")
	out := csv.NewWriter(w)
	_ = out.Write(header)
	for i, day := range series[0] {
		for _, hour := range hours {
			at := day.date.Add(time.Duration(hour) * time.Hour)
			if at.After(now) {
				break
			}
			row := []string{at.Format("2006-01-02 15:04")}
			part := hour
			if !file.hourly {
				part = 23 // the day's last reading
			}
			for _, readings := range series {
				before := reading{}
				if i > 0 && !readings[i].date.Equal(mockseason.SeasonStart(readings[i].date)) {
					before = readings[i-1]
				}
				row = append(row, strconv.FormatFloat(file.value(readings[i], before, part), 'f', 1, 64))
			}
			_ = out.Write(row)
		}
	}
	out.Flush()
}

var albertaFile = regexp.MustCompile(`^envdata_([0-9A-Z]{3,10})_table\.json$`)

// albertaStation is the file of the station asked for: its last 5 days, an hour apart, in Mountain Standard Time.
func (p *proxy) albertaStation(w http.ResponseWriter, r *http.Request) {
	match := albertaFile.FindStringSubmatch(r.PathValue("file"))
	if match == nil {
		p.unmockedRequest(w, r)
		return
	}
	s := station{id: match[1], lat: 51.08, lon: -115.78, feet: 7300}
	local := p.now().UTC().Add(-7 * time.Hour)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	days := s.between(today.AddDate(0, 0, -6), today, today)
	rows := []map[string]any{}
	for i := 1; i < len(days); i++ {
		for hour := range 24 {
			at := days[i].date.Add(time.Duration(hour) * time.Hour)
			if at.After(local) {
				break
			}
			tenth := func(v float64) float64 { return math.Round(v*10) / 10 }
			rows = append(rows, map[string]any{"values": []any{
				at.Format("2006-01-02 15:04:05"), tenth(bcPrecip(days[i], days[i-1], hour)), tenth(bcDepth(days[i], days[i-1], hour)),
				nil, tenth(bcWater(days[i], days[i-1], hour)),
			}})
		}
	}
	column := func(n int, name, unit string) map[string]any {
		return map[string]any{"ts_data_sequence": n, "parameter_name": name, "ts_units": unit}
	}
	writeJSON(w, map[string]any{
		"filecreate_timestamp": local.Format("2006-01-02 15:04:05"), "station_no": s.id, "station_name": fmt.Sprintf("Made-up readings %s", strings.ToUpper(s.id)),
		"ts_metadata": []map[string]any{column(1, "PC", "mm"), column(2, "SD", "cm"), column(3, "SW-SS", "mm"), column(4, "SW", "mm")},
		"data":        rows,
	})
}
