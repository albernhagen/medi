package cloudlogging

import (
	"time"

	"medi/internal/prodlogs"
)

type listRequest struct {
	ResourceNames []string `json:"resourceNames"`
	Filter        string   `json:"filter"`
	OrderBy       string   `json:"orderBy"`
	PageSize      int      `json:"pageSize"`
	PageToken     string   `json:"pageToken,omitempty"`
}

type listResponse struct {
	Entries       []logEntry `json:"entries"`
	NextPageToken string     `json:"nextPageToken"`
}

// logEntry has only what fields asks for.
type logEntry struct {
	Timestamp   time.Time      `json:"timestamp"`
	Severity    string         `json:"severity"`
	TextPayload string         `json:"textPayload"`
	JSONPayload map[string]any `json:"jsonPayload"`
	HTTPRequest *httpRequest   `json:"httpRequest"`
}

type httpRequest struct {
	RequestMethod string `json:"requestMethod"`
	RequestURL    string `json:"requestUrl"`
	Status        int    `json:"status"`
	// Latency is in seconds, such as "0.035s".
	Latency string `json:"latency"`
}

func (e logEntry) entry() prodlogs.Entry {
	out := prodlogs.Entry{Time: e.Timestamp, Severity: prodlogs.ParseSeverity(e.Severity), Text: e.TextPayload, Fields: e.JSONPayload}
	if r := e.HTTPRequest; r != nil {
		// Cloud Run writes a latency for every request. One that can't be read shows as 0 ms.
		duration, _ := time.ParseDuration(r.Latency)
		out.Request = &prodlogs.Request{Method: r.RequestMethod, URL: r.RequestURL, Status: r.Status, Duration: duration}
	}
	return out
}
