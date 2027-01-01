// Package placecandidates finds the spots that two or more users each saved as a custom place, for Medi's owner to
// consider for the official list (MEDI-848, ADR-0941). It works out the rows on each read and stores nothing. A row
// holds no user ID, email or saved point: only a name, a rounded point, a rounded elevation and a count of users.
// It imports no framework or network; internal/areas/firestoreareas implements Source.
package placecandidates

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"unicode"

	"medi/internal/placeregistry"
)

const (
	// RadiusMiles is how close to a group's middle area every other area of the group is.
	RadiusMiles = 1.0
	// MaxRows is the most rows one list holds.
	MaxRows = 50
	// MaxAreas is the most saved areas one list reads: 100 users with 25 areas each. It also bounds the grouping,
	// whose memory grows with the square of the areas that are close together.
	MaxAreas = 2500
	// elevationStepFeet is what a row's elevation is rounded to, so it is no saved point's own.
	elevationStepFeet = 100
	// pointDigits is how many digits make a name one that may be a point. Medi names an unnamed pin by its
	// coordinates, and a pair finer than a row's 2 decimals has at least 7 in the US and Canada.
	pointDigits = 7
	// UnnamedSpot is a row's name when no user of the group gave one that can be shown.
	UnnamedSpot = "Unnamed spot"
	// reachDegrees is a latitude difference just over RadiusMiles, to skip areas too far to be in reach.
	reachDegrees = RadiusMiles / 69
)

// Area is one saved area that is not stored as being on an official place.
type Area struct {
	// UserID only tells users apart. No Candidate holds it.
	UserID         string
	Name           string
	Latitude       float64
	Longitude      float64
	ElevationFeet  float64
	ElevationKnown bool
	// Undecided is an area saved before MEDI-842 and not read since. It is custom unless Listed knows it.
	Undecided bool
}

// Candidate is one spot two or more users saved.
type Candidate struct {
	// Name is the name most of the group's users gave it.
	Name string
	// Latitude and Longitude are the middle of the group's areas, to 2 decimals.
	Latitude  float64
	Longitude float64
	// ElevationFeet is the median of the group's elevations, to the nearest 100 ft.
	ElevationFeet float64
	// ElevationKnown is false when no area of the group has a stored elevation.
	ElevationKnown bool
	Users          int
}

// Source is the port for every user's saved areas.
type Source interface {
	// CustomAreas returns the areas of every user that are custom or not yet decided, in any order. It refuses to
	// read more than maxAreas saved areas.
	CustomAreas(ctx context.Context, maxAreas int) ([]Area, error)
}

// Listed reports whether the official list has a place of this name within a mile of the point: how Medi decides an
// area saved before MEDI-842.
type Listed func(name string, latitude, longitude float64) bool

// Service lists the candidates.
type Service struct {
	source Source
	listed Listed
}

// NewService returns a Service over the saved areas.
func NewService(source Source, listed Listed) *Service {
	return &Service{source: source, listed: listed}
}

// List returns the candidates as Find does. It is never nil without an error.
func (s *Service) List(ctx context.Context) ([]Candidate, error) {
	all, err := s.source.CustomAreas(ctx, MaxAreas)
	if err != nil {
		return nil, err
	}
	custom := slices.DeleteFunc(all, func(a Area) bool {
		return a.Undecided && s.listed(a.Name, a.Latitude, a.Longitude)
	})
	return Find(custom), nil
}

// Find groups the areas and returns at most MaxRows groups with two or more users, most users first. Each group is
// the area with the most users within RadiusMiles of it, together with those areas; an area is in one group only.
// So of any two users' areas within RadiusMiles of each other, at least one is in a row (unless MaxRows cut it).
func Find(list []Area) []Candidate {
	list = slices.Clone(list)
	// A fixed order, so the same areas give the same rows however they were read.
	slices.SortFunc(list, func(a, b Area) int {
		return cmp.Or(cmp.Compare(a.Latitude, b.Latitude), cmp.Compare(a.Longitude, b.Longitude),
			cmp.Compare(a.UserID, b.UserID), cmp.Compare(a.Name, b.Name))
	})
	// near[i] is the areas within RadiusMiles of area i, itself included.
	near := make([][]int, len(list))
	for i, a := range list {
		near[i] = append(near[i], i)
		for j := i + 1; j < len(list) && list[j].Latitude-a.Latitude <= reachDegrees; j++ {
			if placeregistry.DistanceMiles(a.Latitude, a.Longitude, list[j].Latitude, list[j].Longitude) <= RadiusMiles {
				near[i] = append(near[i], j)
				near[j] = append(near[j], i)
			}
		}
	}
	taken := make([]bool, len(list))
	rows := []Candidate{}
	// A group never gains users as others are taken, so the rows come out most users first.
	for len(rows) < MaxRows {
		best, most := -1, 1
		users := map[string]bool{}
		for i := range list {
			if taken[i] {
				continue
			}
			clear(users)
			for _, j := range near[i] {
				if !taken[j] {
					users[list[j].UserID] = true
				}
			}
			if len(users) > most {
				best, most = i, len(users)
			}
		}
		if best < 0 {
			break
		}
		var group []Area
		for _, j := range near[best] {
			if !taken[j] {
				group = append(group, list[j])
				taken[j] = true
			}
		}
		rows = append(rows, candidate(group, most))
	}
	return rows
}

func candidate(group []Area, users int) Candidate {
	var latitude, longitude float64
	var elevations []float64
	for _, a := range group {
		latitude += a.Latitude
		longitude += a.Longitude
		if a.ElevationKnown {
			elevations = append(elevations, a.ElevationFeet)
		}
	}
	n := float64(len(group))
	c := Candidate{
		Name:      commonName(group),
		Latitude:  math.Round(latitude/n*100) / 100,
		Longitude: math.Round(longitude/n*100) / 100,
		Users:     users,
	}
	if len(elevations) > 0 {
		slices.Sort(elevations)
		median := (elevations[(len(elevations)-1)/2] + elevations[len(elevations)/2]) / 2
		c.ElevationFeet, c.ElevationKnown = math.Round(median/elevationStepFeet)*elevationStepFeet, true
	}
	return c
}

// commonName is the name the most users of the group gave their area, whatever its case. A tie goes to the name
// first in the alphabet. Control characters and marks that turn text around are stripped. A name that may be or
// hold a point is not used (see pointDigits), so no row shows a saved point; with no name left it is UnnamedSpot.
func commonName(group []Area) string {
	users := map[string]map[string]bool{}
	spelled := map[string]string{}
	for _, a := range group {
		name, err := placeregistry.NormaliseName(a.Name)
		if err != nil || mayHoldAPoint(name) {
			continue
		}
		key := strings.ToLower(name)
		if users[key] == nil {
			users[key] = map[string]bool{}
			spelled[key] = name
		}
		users[key][a.UserID] = true
		spelled[key] = min(spelled[key], name)
	}
	best := ""
	for key := range users {
		if best == "" || cmp.Or(cmp.Compare(len(users[key]), len(users[best])), cmp.Compare(best, key)) > 0 {
			best = key
		}
	}
	return cmp.Or(spelled[best], UnnamedSpot)
}

// mayHoldAPoint reports a name with pointDigits digits or more, in any script, however they are split.
func mayHoldAPoint(name string) bool {
	digits := 0
	for _, r := range name {
		if unicode.IsDigit(r) {
			digits++
		}
	}
	return digits >= pointDigits
}
