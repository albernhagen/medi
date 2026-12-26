package avalanche

import (
	"regexp"
	"strings"
)

// robotsAllows reports whether a robots.txt body lets userAgent fetch path (RFC 9309). The group
// whose User-agent names this client's product token wins; with none, the "*" group; with neither,
// everything is allowed. The longest matching rule decides, and Allow wins a tie.
func robotsAllows(body, userAgent, path string) bool {
	token := productToken(userAgent)
	type group struct {
		agents []string
		rules  []robotsRule
	}
	var groups []*group
	var current *group
	lastWasAgent := false
	for _, line := range strings.Split(body, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		switch key {
		case "user-agent":
			if current == nil || !lastWasAgent {
				current = &group{}
				groups = append(groups, current)
			}
			current.agents = append(current.agents, strings.ToLower(value))
			lastWasAgent = true
		case "allow", "disallow":
			lastWasAgent = false
			if current == nil || value == "" {
				continue // an empty Disallow allows everything
			}
			current.rules = append(current.rules, robotsRule{allow: key == "allow", pattern: value})
		default:
			lastWasAgent = false
		}
	}

	var named, star []robotsRule
	namedGroup := false
	for _, g := range groups {
		for _, a := range g.agents {
			switch {
			case a == "*":
				star = append(star, g.rules...)
			case token != "" && a == token:
				namedGroup = true
				named = append(named, g.rules...)
			}
		}
	}
	rules := star
	if namedGroup {
		rules = named
	}

	best, allowed := -1, true
	for _, r := range rules {
		if !r.matches(path) {
			continue
		}
		n := len(r.pattern)
		if n > best || (n == best && r.allow) {
			best, allowed = n, r.allow
		}
	}
	return allowed
}

type robotsRule struct {
	allow   bool
	pattern string
}

// matches reports whether the rule's pattern matches path: a prefix match, where * is any run of
// characters and a final $ anchors the end.
func (r robotsRule) matches(path string) bool {
	p := r.pattern
	anchored := strings.HasSuffix(p, "$")
	p = strings.TrimSuffix(p, "$")
	if !strings.Contains(p, "*") && !anchored {
		return strings.HasPrefix(path, p)
	}
	parts := strings.Split(p, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	expr := "^" + strings.Join(parts, ".*")
	if anchored {
		expr += "$"
	}
	re, err := regexp.Compile(expr)
	return err == nil && re.MatchString(path)
}

// productToken is the name at the start of a User-Agent, lower case: "medi" for
// "medi (+https://example.org)" or "medi/1.0".
func productToken(userAgent string) string {
	ua := strings.TrimSpace(userAgent)
	if i := strings.IndexAny(ua, " /"); i >= 0 {
		ua = ua[:i]
	}
	return strings.ToLower(ua)
}
