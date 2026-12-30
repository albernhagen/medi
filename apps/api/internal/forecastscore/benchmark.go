package forecastscore

// BenchmarkSite is a fixed place where the models are scored for everyone, whether or not anyone saved an
// area there (MEDI-369). The nightly measured water job records the same points (measuredwater.
// BenchmarkSites); a test keeps the two lists in step.
type BenchmarkSite struct {
	// ID is a stable slug, such as rogers-pass.
	ID        string
	Name      string
	Latitude  float64
	Longitude float64
}

// BenchmarkSites are the benchmark sites, in the order the page lists them. A US site is scored against its
// nearest SNOTEL station, a Canadian one against its nearest British Columbia station.
var BenchmarkSites = []BenchmarkSite{
	{ID: "rogers-pass", Name: "Rogers Pass", Latitude: 51.3009, Longitude: -117.5195},
}

// BenchmarkResult is one site's scores. Err is set when a source failed for this site; the other sites are
// still scored.
type BenchmarkResult struct {
	Site   BenchmarkSite
	Result Result
	Err    error
}

// Scorer is what Benchmark needs: *Service implements it.
type Scorer interface {
	Scores(latitude, longitude float64) (Result, error)
}

// Benchmark scores every site in order. A site whose sources fail keeps its error and does not stop the
// others. Each site costs what one saved area's scores cost, and is cached the same way.
func Benchmark(scorer Scorer, sites []BenchmarkSite) []BenchmarkResult {
	out := make([]BenchmarkResult, 0, len(sites))
	for _, site := range sites {
		r, err := scorer.Scores(site.Latitude, site.Longitude)
		out = append(out, BenchmarkResult{Site: site, Result: r, Err: err})
	}
	return out
}

// Scored reports whether any model has at least one counted day. A site with none has no scores to show
// yet, rather than scores of 0.
func (r Result) Scored() bool {
	for _, s := range r.Scores {
		if s.Days > 0 {
			return true
		}
	}
	return false
}
