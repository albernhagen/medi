package digest

import "time"

// The freshness lines (MEDI-781): when each source was issued and, for the avalanche forecast, for which
// day. They name the day ("yesterday 4:30 PM"), never an age ("13 hours ago"), so the email reads right
// whenever it is opened. A source with no known time gets no line.

// dayAndTime is t in loc, such as "today 6:55 AM", "yesterday 4:30 PM" or "Mon, Dec 28, 4:30 PM". When the
// area's zone is unknown loc is UTC, so the time says so.
func dayAndTime(t, now time.Time, loc *time.Location) string {
	t, now = t.In(loc), now.In(loc)
	clock := "3:04 PM"
	if loc == time.UTC {
		clock += " MST" // Go's layout for the zone's name: "UTC"
	}
	yesterday := time.Date(now.Year(), now.Month(), now.Day()-1, 12, 0, 0, 0, loc)
	switch t.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return "today " + t.Format(clock)
	case yesterday.Format(time.DateOnly):
		return "yesterday " + t.Format(clock)
	}
	return t.Format("Mon, Jan 2, " + clock)
}

// avalancheFreshness says which day the area's avalanche forecast is for and when it was issued. Empty
// without a publish time, and for a forecast no longer in force, which has its own sentence
// (Avalanche.Note).
//
// A forecast is for the days whose noon, in the area's zone, falls while it is in force; one with no noon in
// it, such as an update at 1 PM that ends at dawn, is for the date halfway through. The area page has the same
// rule and shares these test cases (forecastDay in apps/web/app/forecast/avalanche-forecast.ts): change both.
//
// newerDue means the line says "for today" but the forecast ends by noon in home, the reader's zone, so it is
// not the one the run waits for (validAt). The line alone doesn't tell the reader that a newer one is still to come.
func avalancheFreshness(av Avalanche, now time.Time, home *time.Location) (line string, newerDue bool) {
	if av.PublishedAt.IsZero() || !now.Before(av.ExpiresAt) {
		return "", false
	}
	loc := location(av.TimeZone)
	issued := ", issued " + dayAndTime(av.PublishedAt, now, loc) + "."
	if loc == time.UTC {
		loc = home // An unknown zone: the digest's own day.
	}
	first, last := noonBefore(av.PublishedAt, loc).AddDate(0, 0, 1), noonBefore(av.ExpiresAt, loc)
	if first.After(last) {
		first = noonOf(av.PublishedAt.Add(av.ExpiresAt.Sub(av.PublishedAt)/2), loc)
		last = first
	}
	today := noonOf(now, loc)
	switch {
	case first.After(today):
		// Only in a run after noon, such as one by hand on the local stack.
		return "Avalanche forecast for tomorrow" + issued, false
	case !last.Before(today):
		return "Avalanche forecast for today" + issued, !av.ExpiresAt.After(noonOf(now, home))
	case first.Equal(today.AddDate(0, 0, -1)):
		return "Yesterday's avalanche forecast, still in force.", false
	}
	// One for several days that ends this morning is older than yesterday's, so it gets its date.
	return "Avalanche forecast still in force" + issued, false
}

// noonOf is noon on t's calendar day in loc.
func noonOf(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, loc)
}

// noonBefore is the last noon in loc before t. At noon exactly it is the day before's.
func noonBefore(t time.Time, loc *time.Location) time.Time {
	noon := noonOf(t, loc)
	if !t.After(noon) {
		return noon.AddDate(0, 0, -1)
	}
	return noon
}

// videoFreshness is "Chris Tomer, yesterday 9:08 AM.", from when the video was published.
func videoFreshness(v Video, now time.Time) string {
	if v.PublishedAt.IsZero() {
		return ""
	}
	return "Chris Tomer, " + dayAndTime(v.PublishedAt, now, location(v.TimeZone)) + "."
}

// videoDay is "Mon, Dec 28": the day a video came out, in the area's zone.
func videoDay(at time.Time, v Video) string {
	return at.In(location(v.TimeZone)).Format("Mon, Jan 2")
}

// oldVideo says that the video is older than yesterday's, in the area's zone, or "" when it isn't
// (apps/web/app/forecast/video-summary.ts has the page's).
func oldVideo(v Video, now time.Time) string {
	if v.PublishedAt.IsZero() {
		return ""
	}
	today := now.In(location(v.TimeZone))
	yesterday := time.Date(today.Year(), today.Month(), today.Day()-1, 0, 0, 0, 0, today.Location())
	if !v.PublishedAt.Before(yesterday) {
		return ""
	}
	return "From his video of " + videoDay(v.PublishedAt, v) + ". Medi has no newer summary for this area yet."
}

// summaryFreshness is "Made today 5:31 AM.", from when the AI summary was made.
func summaryFreshness(madeAt, now time.Time, loc *time.Location) string {
	if madeAt.IsZero() {
		return ""
	}
	return "Made " + dayAndTime(madeAt, now, loc) + "."
}
