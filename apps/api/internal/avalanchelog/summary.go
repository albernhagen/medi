package avalanchelog

import "slices"

// Summary counts the avalanches in some reports.
type Summary struct {
	// Avalanches is how many avalanches the reports saw.
	Avalanches int
	// LargestSize is the largest destructive size given; 0 when none was.
	LargestSize float64
	// PersonTriggered is how many a person set off.
	PersonTriggered int
	// Rose counts avalanches by aspect and elevation band, clockwise from north and from above treeline
	// down, only where there are any. An avalanche on two aspects counts in both.
	Rose []RoseCount
}

// RoseCount is one petal of the rose. Aspect or Band is empty for avalanches whose report didn't say.
type RoseCount struct {
	Aspect string
	Band   Band
	Count  int
}

// Summarize counts the avalanches in every report given.
func Summarize(reports []Nearby) Summary {
	out := Summary{Rose: []RoseCount{}}
	type petal struct {
		aspect string
		band   Band
	}
	counts := map[petal]int{}
	for _, r := range reports {
		for _, a := range r.Avalanches {
			out.Avalanches++
			out.LargestSize = max(out.LargestSize, a.Size)
			if a.Trigger == TriggerPerson {
				out.PersonTriggered++
			}
			if len(a.Aspects) == 0 {
				counts[petal{"", a.Band}]++
			}
			for _, aspect := range a.Aspects {
				counts[petal{aspect, a.Band}]++
			}
		}
	}
	for _, aspect := range append(slices.Clone(Aspects), "") {
		for _, band := range []Band{BandAbove, BandNear, BandBelow, ""} {
			if n := counts[petal{aspect, band}]; n > 0 {
				out.Rose = append(out.Rose, RoseCount{Aspect: aspect, Band: band, Count: n})
			}
		}
	}
	return out
}
