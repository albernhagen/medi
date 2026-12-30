package main

import (
	"context"

	"medi/internal/avalanche"
	"medi/internal/config"
	"medi/internal/digest"
	"medi/internal/summary"
)

// caicSetup is who may read CAIC's Regional Discussion and how. With nobody named there is no reader, so
// nothing asks CAIC's site (MEDI-177, ADR-0068).
type caicSetup struct {
	readers []string // the accounts, normalised (ADR-0144)
	reader  digest.RegionalDiscussions
}

// openCAIC builds the reader only when MEDI_CAIC_OWNEREMAIL is set.
func openCAIC(s settings, cfg config.CAICConfig, userAgent string) caicSetup {
	readers := cfg.Readers()
	if len(readers) == 0 {
		return caicSetup{}
	}
	return caicSetup{readers: readers, reader: regionalLookup{avalanche.NewRegionalDiscussionService(s.logger, userAgent)}}
}

// regionalLookup adapts avalanche.RegionalDiscussionService to digest.RegionalDiscussions. The service
// already runs the text through SanitizeHTML; For reduces it to plain text for the email.
type regionalLookup struct {
	service avalanche.RegionalDiscussionService
}

func (r regionalLookup) For(ctx context.Context, a digest.Area) (*digest.RegionalDiscussion, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d, err := r.service.GetRegionalDiscussion(a.Latitude, a.Longitude)
	if err != nil {
		return nil, err
	}
	if d.Expired {
		return nil, nil // the email keeps the link, as the page does
	}
	return &digest.RegionalDiscussion{
		Title:    d.Title,
		IssuedAt: d.IssuedAt,
		TimeZone: "America/Denver",
		Text:     summary.HTMLToText(d.Content),
	}, nil
}
