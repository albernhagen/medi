package waterfactor

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"medi/internal/forecastscore"
)

const (
	// MaxWrites bounds the writes of one run: Firestore applies at most 500 in one all-or-nothing commit.
	MaxWrites = 500
	// MaxStaleDays is how many days before the run's UTC date the scores' last day may be. Older scores
	// give no factor.
	MaxStaleDays = 3
	// MaxKeepDays is how many days before the run's UTC date the scores' last day may be for a stored factor
	// to be kept while no location has fresh scores (ADR-0208).
	MaxKeepDays = 30
)

// ErrTooManyWrites means a run would store and remove more than MaxWrites locations. Nothing is written.
var ErrTooManyWrites = errors.New("the water factors need more writes than one run allows")

// ErrNoScoresQualify means stored factors were kept because the scores can't be trusted to remove them.
// Either the scores list was empty, and nothing is written. Or no location has fresh scores and at least one
// location's scores are too old by no more than MaxKeepDays, so the nightly job may have failed or paused:
// only the factors of locations whose scores are older than MaxKeepDays are removed. A list of only "no
// station" answers still removes the factors.
var ErrNoScoresQualify = errors.New("no location has scores that qualify, so the stored water factors are kept")

// Point is a saved location rounded to hundredths of a degree, as the forecast cache and the forecast
// records round it.
type Point struct {
	LatE2, LonE2 int64
}

// Latitude is the rounded latitude in degrees.
func (p Point) Latitude() float64 { return float64(p.LatE2) / 100 }

// Longitude is the rounded longitude in degrees.
func (p Point) Longitude() float64 { return float64(p.LonE2) / 100 }

// LocationScores is the newest nightly scores for one saved location: the station they paired with it, the
// period, and each model's score for each days-ahead value (forecastscore.Result).
type LocationScores struct {
	Point  Point
	Result forecastscore.Result
}

// Scores gives the newest nightly scores for every saved location.
type Scores interface {
	// Latest lists every saved location that has scores. It must return an error, never an empty or
	// shortened list, when it can't tell that the nightly job ran, can't find the scores that job stored, or
	// can't read all of them: Run can remove the factors of any location a non-empty list leaves out. An
	// empty list with no error means no saved location has scores, and Run still keeps the stored factors.
	Latest(ctx context.Context) ([]LocationScores, error)
}

// Factors is what is stored for one location: its station, the scores' period and one factor per model
// that qualifies. A location with no model that qualifies is never stored.
type Factors struct {
	Point Point
	// Station is the paired station's full id, such as 713:CO:SNTL; Network names its network.
	Station string
	Network string
	// From and To are the scores' first and last day, YYYY-MM-DD.
	From string
	To   string
	// Models is in the scores' order.
	Models     []ModelFactor
	ComputedAt time.Time
}

// Store keeps one entry of factors per location.
type Store interface {
	// Points lists the locations that have stored factors.
	Points(ctx context.Context) ([]Point, error)
	// Apply replaces the factors of every location in put and removes those of every point in remove, all
	// or nothing: when it fails, every earlier entry is as it was.
	Apply(ctx context.Context, put []Factors, remove []Point) error
}

// Report says what one run did.
type Report struct {
	// Locations is how many distinct saved locations had scores.
	Locations int
	// Stored is how many locations got factors; Factors is how many model factors they hold in all.
	Stored  int
	Factors int
	// NoStation is how many locations had no qualifying station or scores; NoModel is how many had a
	// station but no model that qualified.
	NoStation int
	NoModel   int
	// Removed is how many locations lost factors they had before.
	Removed int
}

// Service works out and stores the factors.
type Service struct {
	scores Scores
	store  Store
	now    func() time.Time
}

// NewService returns a Service over its ports and a clock.
func NewService(scores Scores, store Store, now func() time.Time) *Service {
	return &Service{scores: scores, store: store, now: now}
}

// Run is called each time the nightly scores refresh. It works out every location's factors from the
// newest scores, stores them, and removes the factors of a location or model that no longer qualifies.
// An empty scores list removes nothing, and is ErrNoScoresQualify when factors are stored.
// When the scores or the stored factors can't be read, or the factors can't be written, it returns the
// error and the stored factors stay as they were. With ErrNoScoresQualify the report still says what the
// run did: it may have removed expired factors.
func (s *Service) Run(ctx context.Context) (Report, error) {
	latest, err := s.scores.Latest(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read the nightly scores: %w", err)
	}
	stored, err := s.store.Points(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read the stored water factors: %w", err)
	}
	if len(latest) == 0 && len(stored) > 0 {
		// A lost set of scores looks the same as every saved location being deleted, so keep the factors.
		return Report{}, fmt.Errorf("%w: the scores list is empty, %d stored", ErrNoScoresQualify, len(stored))
	}
	now := s.now()
	var report Report
	var put []Factors
	keep := map[Point]bool{}
	for _, l := range pick(latest, now) {
		report.Locations++
		if !qualifies(l.Result, now) {
			report.NoStation++
			continue
		}
		f := Factors{Point: l.Point, Station: l.Result.Station.Triplet, Network: l.Result.Station.Network,
			From: l.Result.From, To: l.Result.To, ComputedAt: now}
		for _, score := range l.Result.Scores {
			if score.DaysAhead != LeadDays || hasModel(f.Models, score.Model) {
				continue
			}
			if m, ok := FactorFor(score); ok {
				f.Models = append(f.Models, m)
			}
		}
		if len(f.Models) == 0 {
			report.NoModel++
			continue
		}
		keep[l.Point] = true
		put = append(put, f)
		report.Stored++
		report.Factors += len(f.Models)
	}
	remove := stale(stored, keep)
	kept := 0
	if waiting, expired := stalled(latest, now); len(waiting) > 0 {
		// The job looks stopped, so keep what is stored, but not past MaxKeepDays: a station that stopped
		// reporting looks the same when no other location has fresh scores.
		candidates := remove
		remove = nil
		for _, p := range candidates {
			if expired[p] && !waiting[p] {
				remove = append(remove, p)
			}
		}
		kept = len(candidates) - len(remove)
	}
	if len(put)+len(remove) > MaxWrites {
		return Report{}, fmt.Errorf("%w: %d", ErrTooManyWrites, len(put)+len(remove))
	}
	if len(put)+len(remove) > 0 {
		if err := s.store.Apply(ctx, put, remove); err != nil {
			return Report{}, fmt.Errorf("store the water factors: %w", err)
		}
	}
	report.Removed = len(remove)
	if kept > 0 {
		return report, fmt.Errorf("%w: %d locations, %d kept, %d removed", ErrNoScoresQualify, report.Locations, kept, report.Removed)
	}
	return report, nil
}

// pick keeps one entry per point, in first-seen order: the first that qualifies, else the first.
func pick(latest []LocationScores, now time.Time) []LocationScores {
	index := map[Point]int{}
	var out []LocationScores
	for _, l := range latest {
		i, seen := index[l.Point]
		if !seen {
			index[l.Point] = len(out)
			out = append(out, l)
			continue
		}
		if !qualifies(out[i].Result, now) && qualifies(l.Result, now) {
			out[i] = l
		}
	}
	return out
}

// stalled looks for a nightly job that stopped. When any location has fresh scores the job is running, and
// both sets are empty. Otherwise waiting holds the points whose scores are too old by no more than
// MaxKeepDays, and expired those whose scores are older than that.
func stalled(latest []LocationScores, now time.Time) (waiting, expired map[Point]bool) {
	waiting, expired = map[Point]bool{}, map[Point]bool{}
	for _, l := range latest {
		age, ok := ageDays(l.Result, now)
		switch {
		case !ok || age < 0:
		case age <= MaxStaleDays:
			return nil, nil
		case age <= MaxKeepDays:
			waiting[l.Point] = true
		default:
			expired[l.Point] = true
		}
	}
	return waiting, expired
}

// qualifies reports whether a location's scores can give factors: a station, a period of MinWindowDays to
// MaxWindowDays, and a last day no more than MaxStaleDays before now's UTC date.
func qualifies(r forecastscore.Result, now time.Time) bool {
	age, ok := ageDays(r, now)
	if !ok || age < 0 || age > MaxStaleDays {
		return false
	}
	from, errFrom := time.Parse(time.DateOnly, r.From)
	to, errTo := time.Parse(time.DateOnly, r.To)
	if errFrom != nil || errTo != nil {
		return false
	}
	days := int(to.Sub(from)/(24*time.Hour)) + 1
	return days >= MinWindowDays && days <= MaxWindowDays
}

// ageDays is how many days before now's UTC date the scores' last day is. ok is false when the scores have
// no station or no readable last day.
func ageDays(r forecastscore.Result, now time.Time) (days int, ok bool) {
	if r.Status != forecastscore.StatusOK || r.Station == nil || r.Station.Triplet == "" {
		return 0, false
	}
	to, err := time.Parse(time.DateOnly, r.To)
	if err != nil {
		return 0, false
	}
	today, _ := time.Parse(time.DateOnly, now.UTC().Format(time.DateOnly))
	return int(today.Sub(to) / (24 * time.Hour)), true
}

func hasModel(models []ModelFactor, name string) bool {
	for _, m := range models {
		if m.Model == name {
			return true
		}
	}
	return false
}

// stale is the stored points that get no factors this run, in a fixed order.
func stale(stored []Point, keep map[Point]bool) []Point {
	var out []Point
	seen := map[Point]bool{}
	for _, p := range stored {
		if !keep[p] && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LatE2 != out[j].LatE2 {
			return out[i].LatE2 < out[j].LatE2
		}
		return out[i].LonE2 < out[j].LonE2
	})
	return out
}
