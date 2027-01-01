package summary

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"medi/internal/htmltext"
)

// plainText marks s as untrusted, cut to limit runes. Empty text is nil, which is missing.
func plainText(s string, limit int) *Text {
	s = htmltext.Clean(s)
	if s == "" {
		return nil
	}
	t := &Text{Untrusted: true, Text: s}
	if utf8.RuneCountInString(s) > limit {
		runes := []rune(s)
		t.Text = strings.TrimRightFunc(string(runes[:limit]), unicode.IsSpace)
		t.Truncated = true
	}
	return t
}

// htmlText reduces HTML to plain text, then works like plainText.
func htmlText(s string, limit int) *Text {
	return plainText(HTMLToText(s), limit)
}

// HTMLToText reduces an HTML fragment to cleaned plain text, with no cut.
func HTMLToText(s string) string { return htmltext.ToPlain(s) }

// maxLabelRunes caps a short label from a source, such as a zone or problem name.
const maxLabelRunes = 120

// label is a short name from a source, cleaned and cut. It is not wrapped as Text, but the bundle as a
// whole is still data from outside Medi.
func label(s string) string {
	t := plainText(s, maxLabelRunes)
	if t == nil {
		return ""
	}
	return t.Text
}

// maxLinkBytes caps a source's link.
const maxLinkBytes = 500

// link returns a source's http(s) link in its escaped form, or "" for anything else or a link over
// maxLinkBytes.
func link(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	u.User = nil // no source needs a user name or password in a link
	if out := u.String(); len(out) <= maxLinkBytes {
		return out
	}
	return ""
}

func labels(in []string, max int) []string {
	out := make([]string, 0, min(len(in), max))
	for _, s := range in {
		if len(out) == max {
			break
		}
		if l := label(s); l != "" {
			out = append(out, l)
		}
	}
	return out
}
