package summary

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// blockTags end a line when they open or close, so paragraphs and list items stay apart.
var blockTags = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "ul": true, "ol": true, "tr": true, "table": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "blockquote": true, "pre": true,
}

// skipTags hold no readable text.
var skipTags = map[string]bool{"script": true, "style": true, "head": true, "title": true}

// plainText marks s as untrusted, cut to limit runes. Empty text is nil, which is missing.
func plainText(s string, limit int) *Text {
	s = cleanText(s)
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
	return plainText(htmlToPlain(s), limit)
}

// HTMLToText reduces an HTML fragment to cleaned plain text, with no cut.
func HTMLToText(s string) string {
	return cleanText(htmlToPlain(s))
}

// htmlToPlain keeps the text of an HTML fragment and drops every tag and attribute.
func htmlToPlain(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return b.String()
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			if skipTags[string(name)] {
				skip++
			}
			if blockTags[string(name)] {
				b.WriteByte('\n')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if skipTags[string(name)] && skip > 0 {
				skip--
			}
			if blockTags[string(name)] {
				b.WriteByte('\n')
			}
		}
	}
}

// cleanText drops control characters and invisible format characters (zero-width, text direction and tag
// characters, which can hide instructions from a reader), trims each line and keeps at most one blank line in a row.
func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := true
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			if !blank {
				out = append(out, "")
			}
			blank = true
			continue
		}
		out = append(out, line)
		blank = false
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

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
