// Package alerts owns which alerts a person can ask for at a saved area, and the defaults (MEDI-582,
// ADR-0250). It only describes the choices: it sends nothing. The areas package keeps them with each
// area. It imports no framework, database or other Medi package.
package alerts

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Type names one kind of alert. The names are stored and used in the API, so never reuse one for
// something else.
type Type string

const (
	// Daily is the morning summary: the daily email about the area, or a notification.
	Daily Type = "daily"
	// Danger is an avalanche danger rating at or above Choice.Level.
	Danger Type = "danger"
	// AvalancheWarning is a warning from the avalanche center.
	AvalancheWarning Type = "avalancheWarning"
	// NewForecast is a newly published avalanche forecast.
	NewForecast Type = "newForecast"
	// Snow is Choice.Inches or more of new snow forecast over the next 24 hours.
	Snow Type = "snow"
	// WeatherWarning is a warning from the weather service.
	WeatherWarning Type = "weatherWarning"
	// NewVideo is a new video of Chris Tomer's with a summary for the area.
	NewVideo Type = "newVideo"
	// ForecastAfterEmail is today's avalanche forecast, when it came out after the area's daily email had gone
	// without it.
	ForecastAfterEmail Type = "forecastAfterEmail"
)

// Limits for the two alerts with an amount.
const (
	MinLevel  = 3
	MaxLevel  = 5
	MinInches = 1
	MaxInches = 36
)

// defaults is every alert type and what a person who changed nothing gets. Only a type with a Level or
// Inches here takes one.
var defaults = map[Type]Choice{
	Daily:            {Email: true},
	Danger:           {Phone: true, Level: 4},
	AvalancheWarning: {Phone: true},
	NewForecast:      {},
	Snow:             {Inches: 6},
	WeatherWarning:   {},
	// Email alone, until notifications are live (MEDI-783).
	NewVideo:           {Email: true},
	ForecastAfterEmail: {Email: true},
}

var (
	// ErrUnknownType means a choice names no alert type.
	ErrUnknownType = errors.New("unknown alert type")
	// ErrInvalidLevel means the danger level is out of range, or another type was given a level.
	ErrInvalidLevel = fmt.Errorf("level is only for the danger alert and must be %d to %d", MinLevel, MaxLevel)
	// ErrInvalidInches means the snow amount is out of range, or another type was given an amount.
	ErrInvalidInches = fmt.Errorf("inches is only for the snow alert and must be %d to %d", MinInches, MaxInches)
)

// Choice is what a person gets for one alert type.
type Choice struct {
	Email bool
	Phone bool
	// Level is the lowest danger rating to alert for; 0 for every type but Danger.
	Level int
	// Inches is the least new snow to alert for; 0 for every type but Snow.
	Inches int
}

// Choices holds a Choice for every alert type.
type Choices map[Type]Choice

// Change is what a person set for one alert type; nil means the default.
type Change struct {
	Email  *bool
	Phone  *bool
	Level  *int
	Inches *int
}

// Changes is what a person set for one area. The zero value means they changed nothing.
type Changes map[Type]Change

// Normalise checks what a person asked for and returns only what differs from the defaults, which is
// what is stored. It returns ErrUnknownType, ErrInvalidLevel or ErrInvalidInches.
func Normalise(asked Changes) (Changes, error) {
	out := Changes{}
	// In name order, so a request with two mistakes always gets the same error.
	for _, t := range slices.Sorted(maps.Keys(asked)) {
		c := asked[t]
		d, ok := defaults[t]
		switch {
		case !ok:
			return nil, ErrUnknownType
		case c.Level != nil && !validLevel(d, *c.Level):
			return nil, ErrInvalidLevel
		case c.Inches != nil && !validInches(d, *c.Inches):
			return nil, ErrInvalidInches
		}
		c = Change{
			Email:  unlessDefault(c.Email, d.Email),
			Phone:  unlessDefault(c.Phone, d.Phone),
			Level:  unlessDefault(c.Level, d.Level),
			Inches: unlessDefault(c.Inches, d.Inches),
		}
		if c != (Change{}) {
			out[t] = c
		}
	}
	return out, nil
}

// Choices is the changes laid over the defaults: one Choice for every alert type. A stored type or
// amount that is no longer allowed is ignored, so older documents still read after the types change.
func (changes Changes) Choices() Choices {
	out := make(Choices, len(defaults))
	for t, d := range defaults {
		c, choice := changes[t], d
		if c.Email != nil {
			choice.Email = *c.Email
		}
		if c.Phone != nil {
			choice.Phone = *c.Phone
		}
		if c.Level != nil && validLevel(d, *c.Level) {
			choice.Level = *c.Level
		}
		if c.Inches != nil && validInches(d, *c.Inches) {
			choice.Inches = *c.Inches
		}
		out[t] = choice
	}
	return out
}

func validLevel(d Choice, level int) bool {
	return d.Level != 0 && level >= MinLevel && level <= MaxLevel
}

func validInches(d Choice, inches int) bool {
	return d.Inches != 0 && inches >= MinInches && inches <= MaxInches
}

func unlessDefault[T comparable](v *T, d T) *T {
	if v == nil || *v == d {
		return nil
	}
	return v
}
