package benchmark

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// MaxSites bounds the configured sites, so one run always fits the command's daily Open-Meteo cap.
const MaxSites = 6

// Station networks a site may name. They are the names measured water is stored under.
const (
	NetworkSNOTEL = "SNOTEL"
	NetworkBC     = "BC snow station"
)

// Site is a fixed place whose forecasts are kept for good (MEDI-367). config.yaml lists them.
type Site struct {
	// ID is a stable slug, such as alta. It is part of every record's ID, so changing it starts a new series.
	ID        string
	Name      string
	Latitude  float64
	Longitude float64
	// ElevationMeters is the elevation the forecast is asked for. It changes snow, not water.
	ElevationMeters float64
	// TimeZone is an IANA name. Its dates are the record's days.
	TimeZone string
	// Stations measure the water the forecasts are scored against, the main one first.
	Stations []Station
}

// Station names one snow station, as measured water does.
type Station struct {
	// Network is NetworkSNOTEL or NetworkBC.
	Network string
	// ID is a SNOTEL triplet such as 713:CO:SNTL, or British Columbia's station ID such as 2A34P.
	ID string
}

var (
	siteID     = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	stationIDs = map[string]*regexp.Regexp{
		NetworkSNOTEL: regexp.MustCompile(`^[0-9]+:[A-Z]{2}:SNTL$`),
		NetworkBC:     regexp.MustCompile(`^[0-9][A-Z][0-9]+P$`),
	}
)

// CheckSites says what is wrong with a site list, before any call is made for it.
func CheckSites(sites []Site) error {
	if len(sites) == 0 {
		return errors.New("benchmark.sites lists no site")
	}
	if len(sites) > MaxSites {
		return fmt.Errorf("benchmark.sites lists %d sites, more than the %d one day's Open-Meteo cap covers", len(sites), MaxSites)
	}
	seen := map[string]bool{}
	for _, s := range sites {
		if err := checkSite(s); err != nil {
			return fmt.Errorf("benchmark site %q: %w", s.ID, err)
		}
		if seen[s.ID] {
			return fmt.Errorf("benchmark site %q is listed twice", s.ID)
		}
		seen[s.ID] = true
	}
	return nil
}

func checkSite(s Site) error {
	switch {
	case !siteID.MatchString(s.ID):
		return errors.New("its id must be lower-case words joined by -")
	case s.Name == "":
		return errors.New("it has no name")
	// A missing coordinate reads as 0, and no site is on the equator or the prime meridian.
	case s.Latitude == 0 || s.Latitude < -90 || s.Latitude > 90 || s.Longitude == 0 || s.Longitude < -180 || s.Longitude > 180:
		return errors.New("it needs a latitude and a longitude in degrees")
	case s.ElevationMeters <= 0 || s.ElevationMeters > 9000:
		return errors.New("it needs an elevation in meters")
	case s.TimeZone == "":
		return errors.New("it has no time zone")
	case len(s.Stations) == 0:
		return errors.New("it has no station")
	}
	if _, err := time.LoadLocation(s.TimeZone); err != nil {
		return fmt.Errorf("its time zone: %w", err)
	}
	for _, station := range s.Stations {
		form, known := stationIDs[station.Network]
		if !known || !form.MatchString(station.ID) {
			return fmt.Errorf("station %q of network %q is neither a SNOTEL triplet nor a British Columbia station", station.ID, station.Network)
		}
	}
	return nil
}
