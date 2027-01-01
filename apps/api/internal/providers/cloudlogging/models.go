package cloudlogging

// listRequest is the body of entries.list.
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

// logEntry is the part of Google's LogEntry that Medi reads. The caller's address, the browser and the other
// request fields Google sends are left out here, so they are never read.
type logEntry struct {
	LogName     string         `json:"logName"`
	Timestamp   string         `json:"timestamp"`
	Severity    string         `json:"severity"`
	TextPayload string         `json:"textPayload"`
	JSONPayload map[string]any `json:"jsonPayload"`
	HTTPRequest *httpRequest   `json:"httpRequest"`
}

type httpRequest struct {
	RequestMethod string `json:"requestMethod"`
	RequestURL    string `json:"requestUrl"`
	Status        int    `json:"status"`
	// Latency is seconds, such as "0.123s".
	Latency string `json:"latency"`
}
