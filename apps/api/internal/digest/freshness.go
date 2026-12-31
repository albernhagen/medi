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

// avalancheFreshness says which day the area's avalanche forecast is for and when it was issued. Which day
// it is for is ValidFor's rule, the one the digest waits by. Empty without a publish time, and for a
// forecast no longer in force, which has its own sentence (Avalanche.Note).
func avalancheFreshness(av Avalanche, now time.Time) string {
	if av.PublishedAt.IsZero() || !now.Before(av.ExpiresAt) {
		return ""
	}
	day := Day(now)
	noon, _ := noonOn(day) // Day always gives a date
	issued := ", issued " + dayAndTime(av.PublishedAt, now, location(av.TimeZone)) + "."
	switch {
	case av.PublishedAt.After(noon):
		// Only in a run after noon, such as one by hand on the local stack.
		return "Avalanche forecast for tomorrow" + issued
	case ValidFor(day, AvalancheForecast{Published: av.PublishedAt, Expires: av.ExpiresAt}), Day(av.PublishedAt) == day:
		return "Avalanche forecast for today" + issued
	}
	return "Yesterday's avalanche forecast, still in force."
}

// videoFreshness is "Chris Tomer, yesterday 9:08 AM.", from when the video was published.
func videoFreshness(v Video, now time.Time) string {
	if v.PublishedAt.IsZero() {
		return ""
	}
	return "Chris Tomer, " + dayAndTime(v.PublishedAt, now, location(v.TimeZone)) + "."
}

// summaryFreshness is "Made today 5:31 AM.", from when the AI summary was made.
func summaryFreshness(madeAt, now time.Time, loc *time.Location) string {
	if madeAt.IsZero() {
		return ""
	}
	return "Made " + dayAndTime(madeAt, now, loc) + "."
}
