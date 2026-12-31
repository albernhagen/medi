package nws

import (
	"errors"
	"time"
)

type PointAPIResponse struct {
	Context  []interface{} `json:"@context"`
	Id       string        `json:"id"`
	Type     string        `json:"type"`
	Geometry struct {
		Type        string    `json:"type"`
		Coordinates []float64 `json:"coordinates"`
	} `json:"geometry"`
	Properties struct {
		Id                  string `json:"@id"`
		Type                string `json:"@type"`
		Cwa                 string `json:"cwa"`
		ForecastOffice      string `json:"forecastOffice"`
		GridId              string `json:"gridId"`
		GridX               int    `json:"gridX"`
		GridY               int    `json:"gridY"`
		Forecast            string `json:"forecast"`
		ForecastHourly      string `json:"forecastHourly"`
		ForecastGridData    string `json:"forecastGridData"`
		ObservationStations string `json:"observationStations"`
		RelativeLocation    struct {
			Type     string `json:"type"`
			Geometry struct {
				Type        string    `json:"type"`
				Coordinates []float64 `json:"coordinates"`
			} `json:"geometry"`
			Properties struct {
				City     string `json:"city"`
				State    string `json:"state"`
				Distance struct {
					UnitCode string  `json:"unitCode"`
					Value    float64 `json:"value"`
				} `json:"distance"`
				Bearing struct {
					UnitCode string `json:"unitCode"`
					Value    int    `json:"value"`
				} `json:"bearing"`
			} `json:"properties"`
		} `json:"relativeLocation"`
		ForecastZone    string `json:"forecastZone"`
		County          string `json:"county"`
		FireWeatherZone string `json:"fireWeatherZone"`
		TimeZone        string `json:"timeZone"`
		RadarStation    string `json:"radarStation"`
	} `json:"properties"`
}

type AFDAPIResponse struct {
	Context struct {
		Version string `json:"@version"`
		Vocab   string `json:"@vocab"`
	} `json:"@context"`
	Id              string    `json:"@id"`
	Id1             string    `json:"id"`
	WmoCollectiveId string    `json:"wmoCollectiveId"`
	IssuingOffice   string    `json:"issuingOffice"`
	IssuanceTime    time.Time `json:"issuanceTime"`
	ProductCode     string    `json:"productCode"`
	ProductName     string    `json:"productName"`
	ProductText     string    `json:"productText"`
}

// AlertsAPIResponse is the answer of /alerts/active: one GeoJSON feature per alert message.
type AlertsAPIResponse struct {
	Type     string         `json:"type"`
	Features []AlertFeature `json:"features"`
}

// AlertFeature is one alert message. The geometry is not read: NWS has already matched the point.
type AlertFeature struct {
	Properties AlertProperties `json:"properties"`
}

// AlertProperties holds the fields Medi reads from an alert, named as in the Common Alerting Protocol. NWS
// sends null for one it doesn't know, which leaves it empty.
type AlertProperties struct {
	// ID is the message's own id, "urn:oid:...". An update is a new message with a new id.
	ID       string `json:"id"`
	AreaDesc string `json:"areaDesc"`
	Sent     string `json:"sent"`
	Onset    string `json:"onset"`
	// Expires is when the message stops being valid; Ends is when the event is expected to end.
	Expires string `json:"expires"`
	Ends    string `json:"ends"`
	// Status is Actual for a real alert, else Exercise, System, Test or Draft.
	Status string `json:"status"`
	// MessageType is Alert, Update or Cancel.
	MessageType string `json:"messageType"`
	// Severity is Extreme, Severe, Moderate, Minor or Unknown.
	Severity string `json:"severity"`
	// Event is the alert's name, such as "Winter Storm Warning".
	Event       string `json:"event"`
	SenderName  string `json:"senderName"`
	Description string `json:"description"`
	Instruction string `json:"instruction"`
	// References are the earlier messages this one replaces.
	References []AlertReference `json:"references"`
	Parameters AlertParameters  `json:"parameters"`
}

// AlertParameters holds what NWS adds to the protocol's own fields.
type AlertParameters struct {
	// VTEC are the event codes, such as "/O.CON.KGJT.WS.W.0012.000000T0000Z-261227T1200Z/" (National Weather
	// Service Instruction 10-1703). Some alerts have none.
	VTEC []string `json:"VTEC"`
}

// AlertReference names an earlier message.
type AlertReference struct {
	Identifier string `json:"identifier"`
	Sent       string `json:"sent"`
}

// check returns an error for an answer that is not a readable list of alerts, so a change in the feed shows
// as a failure and never as "no alerts".
func (r *AlertsAPIResponse) check() error {
	if r.Type != "FeatureCollection" || r.Features == nil {
		return errors.New("the answer is not a list of alerts")
	}
	for _, f := range r.Features {
		if f.Properties.ID == "" || f.Properties.Event == "" {
			return errors.New("an alert has no id or no event name")
		}
	}
	return nil
}
