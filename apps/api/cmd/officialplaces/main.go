// Command officialplaces checks the list of official places (internal/officialplaces/places.yaml), so a wrong
// point or name is found before it is merged (MEDI-840, ADR-0336):
//
//	go run ./cmd/officialplaces check -offline              # the file alone, no network
//	go run ./cmd/officialplaces check                       # the file, then every entry against live lookups
//	go run ./cmd/officialplaces check molas-pass-co alta-ut # the file, then these entries only
//
// The live check needs MEDI_APP_USERAGENT. For each entry it asks OpenStreetMap's Nominatim once, USGS once
// (Open-Meteo when USGS has no answer) and Photon at most twice, one entry at a time with entryPause between
// them. It exits with 1 when an entry fails a check or a lookup, and with 2 when it is called wrongly.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"time"

	"medi/internal/config"
	"medi/internal/location"
	"medi/internal/officialplaces"
	"medi/internal/places"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/photon"
	"medi/internal/timezone"
)

// entryPause keeps the run under the one request a second Nominatim allows an application.
const entryPause = 1500 * time.Millisecond

// deps is what one run needs. Tests pass fakes.
type deps struct {
	load func() (*officialplaces.List, error)
	// open builds the live lookups. It isn't called with -offline or for a file that is wrong.
	open  func() (officialplaces.Lookups, error)
	pause func()
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, deps{
		load:  officialplaces.Load,
		open:  openLookups,
		pause: func() { time.Sleep(entryPause) },
	}))
}

const usage = "usage: officialplaces check [-offline] [id ...]"

// run is the whole command; it returns the exit code.
func run(args []string, stdout, stderr io.Writer, d deps) int {
	if len(args) == 0 || args[0] != "check" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	flags := flag.NewFlagSet("officialplaces check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	offline := flags.Bool("offline", false, "check the file only, without the network")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}

	list, err := d.load()
	if err != nil {
		fmt.Fprintln(stdout, err)
		return 1
	}
	all := list.All()
	fmt.Fprintf(stdout, "The file is valid: %d places.\n", len(all))

	chosen, err := choose(all, flags.Args())
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 2
	}
	if *offline {
		return 0
	}
	lookups, err := d.open()
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	failed := 0
	for i, p := range chosen {
		if i > 0 {
			d.pause()
		}
		reasons := officialplaces.Check(p, lookups)
		for _, reason := range reasons {
			fmt.Fprintf(stdout, "%s: %s\n", p.ID, reason)
		}
		if len(reasons) > 0 {
			failed++
		}
	}
	fmt.Fprintf(stdout, "Checked %d places against the live lookups: %d failed.\n", len(chosen), failed)
	if failed > 0 {
		return 1
	}
	return 0
}

// choose returns the places with these IDs, or all of them when there are none.
func choose(all []officialplaces.Place, ids []string) ([]officialplaces.Place, error) {
	if len(ids) == 0 {
		return all, nil
	}
	var chosen []officialplaces.Place
	for _, id := range ids {
		i := slices.IndexFunc(all, func(p officialplaces.Place) bool { return p.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("no official place has the id %q", id)
		}
		chosen = append(chosen, all[i])
	}
	return chosen, nil
}

// openLookups builds the location lookup and the place search, the same way the API does.
func openLookups() (officialplaces.Lookups, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	// The report holds every failure, so the providers' own logs would only say it twice.
	logger := slog.New(slog.DiscardHandler)
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, err
	}
	budget := openmeteo.NewDailyBudget(cfg.OpenMeteo.DailyCap, time.Now, logger)
	return lookups{
		locations: location.NewLocationService(logger, cfg.App.UserAgent, tzSvc, budget),
		search:    photon.NewClient(logger, cfg.App.UserAgent),
	}, nil
}

// lookups adapts Medi's location lookup and place search to officialplaces.Lookups.
type lookups struct {
	locations location.Service
	search    places.Provider
}

func (l lookups) Spot(latitude, longitude float64) (officialplaces.Spot, error) {
	point, err := l.locations.GetForecastPoint(latitude, longitude)
	if err != nil {
		return officialplaces.Spot{}, err
	}
	if point == nil {
		return officialplaces.Spot{}, errors.New("no answer")
	}
	return officialplaces.Spot{
		Name: point.Location.Name, ElevationFeet: point.Elevation.Feet, ElevationSource: string(point.ElevationSource),
	}, nil
}

func (l lookups) Near(latitude, longitude, miles float64) ([]officialplaces.Feature, error) {
	return features(l.search.Near(latitude, longitude, miles, places.ProviderLimit))
}

func (l lookups) Search(query string) ([]officialplaces.Feature, error) {
	return features(l.search.Search(query, places.ProviderLimit))
}

func features(found []places.Candidate, err error) ([]officialplaces.Feature, error) {
	if err != nil {
		return nil, err
	}
	out := make([]officialplaces.Feature, 0, len(found))
	for _, c := range found {
		out = append(out, officialplaces.Feature{Name: c.Name, Latitude: c.Latitude, Longitude: c.Longitude})
	}
	return out, nil
}
