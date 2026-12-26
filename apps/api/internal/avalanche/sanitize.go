package avalanche

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// allowedTags are the basic formatting tags kept in forecast text. They keep no
// attributes, except href on links.
var allowedTags = map[string]bool{
	"p": true, "br": true, "hr": true,
	"b": true, "strong": true, "i": true, "em": true, "u": true,
	"ul": true, "ol": true, "li": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"blockquote": true, "a": true,
	"table": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true,
}

// voidTags have no closing tag.
var voidTags = map[string]bool{"br": true, "hr": true}

// droppedWithContent are tags whose content is code or markup, not forecast words.
// The tag and everything inside it is removed. <embed> is not here: it never closes, so it is removed
// like any other tag that isn't allowed, or the words after it would be lost.
var droppedWithContent = map[string]bool{
	"script": true, "style": true, "iframe": true, "object": true,
	"noscript": true, "template": true, "svg": true, "math": true, "head": true, "title": true,
}

// SanitizeHTML keeps the words of an avalanche.org text field and only basic
// formatting tags. Every attribute is removed, except an http(s) href on a link.
// Scripts, styles and embedded objects are removed with their content; any other
// tag is removed and its words kept. The words themselves are never changed:
// avalanche.org's terms forbid changing a forecast's intent.
func SanitizeHTML(in string) string {
	if in == "" {
		return ""
	}

	var out strings.Builder
	var open []string // allowed tags opened and not yet closed
	skip := ""        // the dropped tag we are inside, if any
	skipDepth := 0

	z := html.NewTokenizer(strings.NewReader(in))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break // io.EOF or a malformed tail: stop and close what is open
		}
		tok := z.Token()
		name := tok.Data

		if skip != "" {
			switch {
			case tt == html.StartTagToken && name == skip:
				skipDepth++
			case tt == html.EndTagToken && name == skip:
				skipDepth--
				if skipDepth == 0 {
					skip = ""
				}
			}
			continue
		}

		switch tt {
		case html.TextToken:
			out.WriteString(html.EscapeString(tok.Data))
		case html.StartTagToken, html.SelfClosingTagToken:
			if droppedWithContent[name] {
				if tt == html.StartTagToken {
					skip, skipDepth = name, 1
				}
				continue
			}
			if !allowedTags[name] {
				continue
			}
			out.WriteString("<" + name)
			if name == "a" {
				if href, ok := safeHref(tok.Attr); ok {
					out.WriteString(` href="` + html.EscapeString(href) + `" rel="noopener noreferrer nofollow"`)
				}
			}
			out.WriteString(">")
			if !voidTags[name] && tt == html.StartTagToken {
				open = append(open, name)
			}
		case html.EndTagToken:
			if !allowedTags[name] || voidTags[name] {
				continue
			}
			// Close up to the matching open tag; ignore a stray closing tag.
			for i := len(open) - 1; i >= 0; i-- {
				if open[i] == name {
					for j := len(open) - 1; j >= i; j-- {
						out.WriteString("</" + open[j] + ">")
					}
					open = open[:i]
					break
				}
			}
		}
		// Comments and doctypes are dropped.
	}

	for i := len(open) - 1; i >= 0; i-- {
		out.WriteString("</" + open[i] + ">")
	}
	// Avalanche Canada ends many texts with empty paragraphs, which would show as blank lines.
	return strings.ReplaceAll(out.String(), "<p></p>", "")
}

// safeHref returns the link's href when it is an absolute http or https URL.
func safeHref(attrs []html.Attribute) (string, bool) {
	for _, a := range attrs {
		if a.Key != "href" {
			continue
		}
		u := httpURL(a.Val)
		return u, u != ""
	}
	return "", false
}

// httpURL returns raw when it is an absolute http or https URL, else an empty string, so
// that a client can use the result as a link.
func httpURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return ""
	}
	return u.String()
}
