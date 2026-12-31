package avalanche

import (
	"fmt"
	"medi/internal/providers/nac"
	"strconv"
	"strings"
	"time"
)

// noticeKind is what avalanche.org's map-layer word for a zone's warning product means, and false for a
// word Medi doesn't know. "warning" is recorded in testdata; "watch" and "special" have not been seen live.
func noticeKind(product string) (NoticeKind, bool) {
	switch p := strings.ToLower(strings.TrimSpace(product)); {
	case p == "warning":
		return NoticeWarning, true
	case p == "watch":
		return NoticeWatch, true
	case strings.HasPrefix(p, "special"):
		return NoticeSpecial, true
	default:
		return "", false
	}
}

// zoneNotices is the avalanche warning, watch or special bulletin in effect for a US zone, or none. The
// map layer only names it, so its text and expiry time take a second request, made only for a zone the
// map flags. When that fails, the notice stays with no text: a warning is never lost with its words.
func (s *avalancheService) zoneNotices(zone *nac.MapLayerFeature) []Notice {
	product := zone.Properties.Warning.Product
	if product == "" {
		return nil
	}
	logger := s.logger.With("center_id", zone.Properties.CenterId, "zone_id", zone.Id, "product", product)
	kind, ok := noticeKind(product)
	if !ok {
		logger.Warn("avalanche.org names a warning product Medi doesn't know; it is not shown")
		return nil
	}
	resp, err := s.getZoneWarning(zone.Properties.CenterId, zone.Id, product)
	switch {
	case err != nil:
		logger.Error("failed to get the avalanche warning's text", "error", err)
		return []Notice{{Kind: kind}}
	case !isProduct(resp, product):
		logger.Error("avalanche.org's answer is not the avalanche warning it names")
		return []Notice{{Kind: kind}}
	case !resp.ExpiresTime.IsZero() && !s.now().Before(resp.ExpiresTime):
		return nil
	}
	// A line break keeps the two texts apart when neither has tags of its own.
	texts := nonEmpty(SanitizeHTML(resp.BottomLine), SanitizeHTML(resp.HazardDiscussion))
	return []Notice{{Kind: kind, ID: strconv.Itoa(resp.Id), Content: strings.Join(texts, "<br><br>")}}
}

// isProduct reports whether resp is a published product of the type asked for. Anything else, such as
// the zone's forecast, must not be quoted as the warning.
func isProduct(resp *nac.WarningResponse, product string) bool {
	return resp != nil && resp.Id != 0 && strings.EqualFold(strings.TrimSpace(resp.ProductType), strings.TrimSpace(product))
}

// getZoneWarning returns a zone's warning, cached like its forecast: for forecastTTL but never past its
// own expiry time, and for retryTTL when it failed, has expired or isn't the product asked for.
func (s *avalancheService) getZoneWarning(centerId string, zoneId int, product string) (*nac.WarningResponse, error) {
	now := s.now()
	return s.warningCache.Load(fmt.Sprintf("%s/%d/%s", centerId, zoneId, product), now,
		func() (*nac.WarningResponse, error) {
			return s.forecastProvider.GetWarning(centerId, zoneId, product)
		},
		func(resp *nac.WarningResponse, err error) time.Duration {
			switch {
			case err != nil || !isProduct(resp, product):
				return retryTTL
			case resp.ExpiresTime.IsZero():
				return forecastTTL
			case !now.Before(resp.ExpiresTime):
				return retryTTL
			}
			return min(forecastTTL, resp.ExpiresTime.Sub(now))
		})
}
