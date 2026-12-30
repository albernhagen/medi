package absnow

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"medi/internal/snowpack"
)

// The stations and their past years ship with the adapter (MEDI-494): see data/README.md. Alberta's own site
// gives only each station's last 5 days.
var (
	//go:embed data/stations.csv
	stationsCSV []byte
	//go:embed data/daily-water-mm.csv
	pastWaterCSV []byte
)

const (
	dateLayout = "2006-01-02"
	mmPerInch  = 25.4
	ftPerMetre = 3.28084
	// maxWaterMM bounds a plausible snow water value; anything outside 0 to it is missing.
	maxWaterMM = 5000
)

// stationIDPattern is an Alberta station id, such as 05BB803: two digits, two capital letters, three digits.
var stationIDPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{2}[0-9]{3}$`)

// pastData is the data file, read once: the stations and each station's past daily water in inches, oldest
// first, a missing day left out.
type pastData struct {
	stations []snowpack.NetworkStation
	known    map[string]bool
	water    map[string][]snowpack.WaterValue
}

// parsePast reads the two embedded files.
func parsePast(stationsFile, waterFile []byte) (*pastData, error) {
	out := &pastData{known: map[string]bool{}, water: map[string][]snowpack.WaterValue{}}
	r := csv.NewReader(bytes.NewReader(stationsFile))
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("stations.csv: %w", err)
	}
	if len(rows) < 2 || strings.Join(rows[0], ",") != "id,name,latitude,longitude,elevation_m" {
		return nil, errors.New("stations.csv: no stations or an unexpected header")
	}
	for i, row := range rows[1:] {
		if len(row) != 5 || !stationIDPattern.MatchString(row[0]) || out.known[row[0]] {
			return nil, fmt.Errorf("stations.csv: bad row %d", i+2)
		}
		lat, err1 := strconv.ParseFloat(row[2], 64)
		lon, err2 := strconv.ParseFloat(row[3], 64)
		elev, err3 := strconv.ParseFloat(row[4], 64)
		if err := errors.Join(err1, err2, err3); err != nil {
			return nil, fmt.Errorf("stations.csv: row %d: %w", i+2, err)
		}
		out.known[row[0]] = true
		out.stations = append(out.stations, snowpack.NetworkStation{
			ID: row[0], Name: row[1], Latitude: lat, Longitude: lon,
			ElevationFt: math.Round(elev * ftPerMetre), URL: StationPageURL,
		})
	}

	r = csv.NewReader(bytes.NewReader(waterFile))
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("daily-water-mm.csv: no header: %w", err)
	}
	if len(header) < 2 || header[0] != "date" {
		return nil, errors.New("daily-water-mm.csv: the first column is not date")
	}
	// Columns are matched to stations by id, never position.
	ids := make([]string, len(header))
	for i := 1; i < len(header); i++ {
		if !out.known[header[i]] {
			return nil, fmt.Errorf("daily-water-mm.csv: column %q is not a station in stations.csv", header[i])
		}
		ids[i] = header[i]
	}
	for line := 2; ; line++ {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("daily-water-mm.csv: line %d: %w", line, err)
		}
		if _, err := time.Parse(dateLayout, record[0]); err != nil {
			return nil, fmt.Errorf("daily-water-mm.csv: line %d: bad date %q", line, record[0])
		}
		for i := 1; i < len(record); i++ {
			if record[i] == "" {
				continue
			}
			mm, err := strconv.ParseFloat(record[i], 64)
			if err != nil || !plausible(mm) {
				continue
			}
			out.water[ids[i]] = append(out.water[ids[i]], snowpack.WaterValue{Date: record[0], WaterIn: mm / mmPerInch})
		}
	}
	return out, nil
}

// plausible reports whether a snow water value in mm can be real.
func plausible(mm float64) bool {
	return !math.IsNaN(mm) && !math.IsInf(mm, 0) && mm >= 0 && mm <= maxWaterMM
}
