package main

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"medi/internal/avalanchelog"

	"github.com/gin-gonic/gin"
)

// AvalancheMapResponse is the avalanches in a map box for a range of days (MEDI-692).
type AvalancheMapResponse struct {
	// Grouped is true when more than 500 avalanches matched. They are then in groups and not in avalanches.
	Grouped bool `json:"grouped"`
	// Avalanches are newest first, one by one; empty when grouped.
	Avalanches []MapAvalancheResponse `json:"avalanches"`
	// Groups are the avalanches in each cell of a grid over the box, at most 256; empty when not grouped.
	Groups []MapGroupResponse `json:"groups"`
	// Summary counts every avalanche that matched, grouped or not.
	Summary MapSummaryResponse `json:"summary"`
	// Sources credits each source and says how current it is.
	Sources []ActivitySourceResponse `json:"sources"`
	// FieldReports are there only when include asks for them (MEDI-813).
	FieldReports *MapFieldReportsResponse `json:"fieldReports,omitempty"`
}

// MapFieldReportsResponse is the field reports in the box and the days: what people saw, also when nothing slid.
type MapFieldReportsResponse struct {
	// Grouped is true when there are more than 500. They are then in groups and not in reports.
	Grouped bool `json:"grouped"`
	// Count is how many there are, grouped or not.
	Count int `json:"count" example:"12"`
	// Reports are newest first, one by one; empty when grouped.
	Reports []MapFieldReportResponse `json:"reports"`
	// Groups are the reports in each cell of a grid over the box, at most 256; empty when not grouped.
	Groups []MapReportGroupResponse `json:"groups"`
}

// MapFieldReportResponse is one field report. Its text is a stranger's plain text: show it as text, never as HTML.
type MapFieldReportResponse struct {
	// ID names the report within its source.
	ID string `json:"id" example:"report-1111"`
	// Source is the ID of the entry in sources it came from.
	Source string `json:"source" example:"avcan"`
	// URL is the original report, or the source's page when the report has no known address.
	URL string `json:"url" example:"https://avalanche.ca/min"`
	// Date is the day of the observation, YYYY-MM-DD.
	Date      string  `json:"date" example:"2026-12-24"`
	Latitude  float64 `json:"latitude" example:"51.3"`
	Longitude float64 `json:"longitude" example:"-117.52"`
	// ApproximateLocation is true when the source moved the position on purpose to hide the exact place.
	ApproximateLocation bool `json:"approximateLocation"`
	// Cracking and Collapsing are true when the observer noted that sign of instability.
	Cracking   bool `json:"cracking"`
	Collapsing bool `json:"collapsing"`
	// NoSigns is true when the observer looked for both and saw neither. With all three false, nobody said.
	NoSigns bool `json:"noSigns"`
	// SawAvalanche is true when the observer saw an avalanche, also when it isn't among the avalanches here.
	SawAvalanche bool `json:"sawAvalanche"`
	// Text is the report's first lines, cut at 500 bytes with an ellipsis. It keeps its line breaks.
	Text string `json:"text"`
}

// MapReportGroupResponse is the field reports of one cell. Its point is their average position.
type MapReportGroupResponse struct {
	Latitude  float64 `json:"latitude" example:"39.6123"`
	Longitude float64 `json:"longitude" example:"-106.0421"`
	Count     int     `json:"count" example:"42"`
	// Unstable is how many of them noted cracking or collapsing.
	Unstable int `json:"unstable" example:"5"`
}

// MapAvalancheResponse is one avalanche. Its text is a stranger's plain text: show it as text, never as HTML.
type MapAvalancheResponse struct {
	// ID names the avalanche within its source: the report's ID, a dot and the avalanche's place in the report.
	ID string `json:"id" example:"0d6f1c2e-1111-4a5b-9c1d-000000000001.1"`
	// Source is the ID of the entry in sources it came from.
	Source string `json:"source" example:"avcan"`
	// ReportID is the same for the avalanches of one report. They share the link, date, point and text.
	ReportID string `json:"reportId" example:"0d6f1c2e-1111-4a5b-9c1d-000000000001"`
	// URL is the original report, or the source's page when the report has no known address.
	URL string `json:"url" example:"https://avalanche.ca/min"`
	// Date is the day of the observation, YYYY-MM-DD.
	Date      string  `json:"date" example:"2026-12-24"`
	Latitude  float64 `json:"latitude" example:"51.3"`
	Longitude float64 `json:"longitude" example:"-117.52"`
	// Size is the destructive size, 1 to 5 in halves; null when not known.
	Size    *float64 `json:"size" extensions:"x-nullable" example:"2.5"`
	Trigger string   `json:"trigger" enums:"natural,person,explosive,other,unknown"`
	// Type is slab, loose, cornice or glide; empty when not known.
	Type string `json:"type" example:"slab"`
	// Problem is a code such as stormSlab, windSlab or looseWet; empty when not known.
	Problem string `json:"problem" example:"stormSlab"`
	// Aspects are compass points: N, NE, E, SE, S, SW, W or NW.
	Aspects []string `json:"aspects" example:"N,NE"`
	// Elevations are belowTreeline, nearTreeline or aboveTreeline.
	Elevations []string `json:"elevations" example:"aboveTreeline"`
	// Text is the report's, cut at 1,000 bytes with an ellipsis. It keeps its line breaks.
	Text string `json:"text"`
	// FieldReport is the field report that tells of it. It is there only with include=reports, when Medi has one.
	FieldReport *MapFieldReportResponse `json:"fieldReport,omitempty"`
}

// MapGroupResponse is the avalanches of one cell. Its point is their average position.
type MapGroupResponse struct {
	Latitude  float64 `json:"latitude" example:"39.6123"`
	Longitude float64 `json:"longitude" example:"-106.0421"`
	Count     int     `json:"count" example:"42"`
	// LargestSize is the largest destructive size; null when none has one.
	LargestSize *float64 `json:"largestSize" extensions:"x-nullable" example:"3"`
}

// MapSummaryResponse is the pattern of the avalanches that matched.
type MapSummaryResponse struct {
	ActivitySummaryResponse
	// Months counts them by month of any year, from January, without the months that have none.
	Months []MapMonthResponse `json:"months"`
}

// MapMonthResponse is one month's count.
type MapMonthResponse struct {
	Month int `json:"month" example:"12" minimum:"1" maximum:"12"`
	Count int `json:"count" example:"17"`
}

// handleGetAvalancheMap godoc
// @Summary Get the avalanches in a map box for a range of days
// @Description Returns the avalanches people reported in a box, from one day to another, both included. Up to 500 come one by one, newest first. When more match, grouped is true and they come as groups, one for each cell of a 16 by 16 grid over the box that has any. The summary counts every avalanche that matched, by aspect and elevation band and by month. The box is at most 60 degrees from south to north and 120 from west to east, and can't cross the 180th meridian. With include=reports the answer also has fieldReports: what people saw in the box and the days, under the same limit of 500 and the same grid. A field report with an avalanche listed one by one is not among them: it is that avalanche's fieldReport. When the avalanches are grouped, every field report is among them. A season whose list is still being made gives no field reports, and its source is marked stale. include=onlyReports gives every field report and no avalanche. Of the filters, only month applies to field reports. The same request gets the same answer for 5 minutes. Only the accounts that may read CAIC's Regional Discussion get CAIC's records: for any other account they are not in the avalanches, the field reports, the groups, the counts or the sources. 400 says in plain words what is wrong with the request. 503 with code store_unavailable means the store can't be read.
// @Tags avalanche
// @Produce json
// @Param west query number true "Western edge in decimal degrees" minimum(-180) maximum(180) example(-109.1)
// @Param south query number true "Southern edge in decimal degrees" minimum(-90) maximum(90) example(36.9)
// @Param east query number true "Eastern edge in decimal degrees" minimum(-180) maximum(180) example(-102)
// @Param north query number true "Northern edge in decimal degrees" minimum(-90) maximum(90) example(41.1)
// @Param from query string true "First day, YYYY-MM-DD" example(2026-10-01)
// @Param to query string true "Last day, YYYY-MM-DD" example(2026-12-31)
// @Param size query number false "Smallest destructive size; leaves out avalanches without one" minimum(1) maximum(5)
// @Param trigger query string false "What set it off" Enums(natural, person, explosive, other, unknown)
// @Param aspect query string false "An aspect it ran on, or unknown for none given" Enums(N, NE, E, SE, S, SW, W, NW, unknown)
// @Param elevation query string false "An elevation band it ran in, or unknown for none given" Enums(belowTreeline, nearTreeline, aboveTreeline, unknown)
// @Param month query int false "Month of any year" minimum(1) maximum(12)
// @Param include query string false "Adds the field reports, or gives them in the place of the avalanches" Enums(reports, onlyReports)
// @Success 200 {object} AvalancheMapResponse
// @Failure 400 {object} ErrorResponse
// @Failure 503 {object} ErrorResponse
// @Router /avalanche/map [get]
func (app *App) handleGetAvalancheMap(c *gin.Context) {
	// The answer depends on the account: never let a cache share it.
	c.Header("Cache-Control", "private, no-store")
	q, problem := mapQuery(c)
	if problem != "" {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: problem})
		return
	}
	access := avalanchelog.Access{CAIC: app.isCAICReader(c.Request.Context())}
	answer, err := app.avalancheLog.Map(c.Request.Context(), q, access)
	var wrong avalanchelog.QueryError
	switch {
	case errors.As(err, &wrong):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: string(wrong)})
	case err != nil:
		app.logger.Error("failed to read the avalanche map", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "the avalanche map can't be read right now", Code: "store_unavailable"})
	default:
		c.JSON(http.StatusOK, toAvalancheMapResponse(answer))
	}
}

// mapQuery reads the numbers and texts of a request, and says what isn't one. avalanchelog checks the values.
func mapQuery(c *gin.Context) (q avalanchelog.MapQuery, problem string) {
	for _, edge := range []struct {
		name string
		to   *float64
	}{{"west", &q.MinLongitude}, {"south", &q.MinLatitude}, {"east", &q.MaxLongitude}, {"north", &q.MaxLatitude}} {
		var err error
		if *edge.to, err = strconv.ParseFloat(c.Query(edge.name), 64); err != nil {
			return q, "west, south, east and north must be numbers"
		}
	}
	if size := c.Query("size"); size != "" {
		var err error
		if q.MinSize, err = strconv.ParseFloat(size, 64); err != nil || q.MinSize == 0 {
			return q, "size must be 1 to 5"
		}
	}
	if month := c.Query("month"); month != "" {
		var err error
		if q.Month, err = strconv.Atoi(month); err != nil || q.Month == 0 {
			return q, "month must be 1 to 12"
		}
	}
	q.From, q.To = c.Query("from"), c.Query("to")
	q.Trigger, q.Aspect, q.Elevation = c.Query("trigger"), c.Query("aspect"), c.Query("elevation")
	q.Include = c.Query("include")
	return q, ""
}

func toAvalancheMapResponse(answer avalanchelog.MapAnswer) AvalancheMapResponse {
	resp := AvalancheMapResponse{Grouped: answer.Grouped, Avalanches: []MapAvalancheResponse{}, Groups: []MapGroupResponse{},
		Summary: MapSummaryResponse{ActivitySummaryResponse: toActivitySummary(answer.Summary), Months: []MapMonthResponse{}},
		Sources: toActivitySources(answer.Credits)}
	for _, f := range answer.Features {
		avalanche := MapAvalancheResponse{
			ID: f.ReportID + "." + strconv.Itoa(f.Number), Source: f.Source, ReportID: f.ReportID, URL: f.URL, Date: f.ObservedOn,
			Latitude: f.Latitude, Longitude: f.Longitude, Size: f.DestructiveSize, Trigger: f.Trigger, Type: f.Type, Problem: f.Problem,
			Aspects: append([]string{}, f.Aspects...), Elevations: append([]string{}, f.Elevations...), Text: f.Text,
		}
		if f.Report != nil {
			report := toMapFieldReport(*f.Report)
			avalanche.FieldReport = &report
		}
		resp.Avalanches = append(resp.Avalanches, avalanche)
	}
	for _, cell := range answer.Cells {
		resp.Groups = append(resp.Groups, MapGroupResponse{Latitude: cell.Latitude, Longitude: cell.Longitude, Count: cell.Count, LargestSize: cell.LargestSize})
	}
	for _, month := range answer.Months {
		resp.Summary.Months = append(resp.Summary.Months, MapMonthResponse(month))
	}
	if answer.Reports != nil {
		resp.FieldReports = toMapFieldReports(*answer.Reports)
	}
	return resp
}

func toMapFieldReports(found avalanchelog.MapReports) *MapFieldReportsResponse {
	out := &MapFieldReportsResponse{Grouped: found.Grouped, Count: found.Count, Reports: []MapFieldReportResponse{}, Groups: []MapReportGroupResponse{}}
	for _, r := range found.Listed {
		out.Reports = append(out.Reports, toMapFieldReport(r))
	}
	for _, cell := range found.Cells {
		out.Groups = append(out.Groups, MapReportGroupResponse{Latitude: cell.Latitude, Longitude: cell.Longitude, Count: cell.Count, Unstable: cell.Unstable})
	}
	return out
}

func toMapFieldReport(r avalanchelog.MapReport) MapFieldReportResponse {
	noted := func(code string) bool {
		return slices.ContainsFunc(r.Signs, func(s avalanchelog.Sign) bool { return s.Code == code })
	}
	return MapFieldReportResponse{ID: r.ReportID, Source: r.Source, URL: r.URL, Date: r.ObservedOn, Latitude: r.Latitude, Longitude: r.Longitude,
		ApproximateLocation: r.ApproximateLocation, Cracking: noted(avalanchelog.SignCracking), Collapsing: noted(avalanchelog.SignCollapsing),
		NoSigns: noted(avalanchelog.SignNone), SawAvalanche: r.SawAvalanche, Text: r.Text}
}
