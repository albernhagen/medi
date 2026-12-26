package avalanche

import "testing"

func TestRobotsAllows(t *testing.T) {
	const ua = "medi (+https://example.org/contact)"
	const path = "/avid/products/all?includeExpired=true&productType=regionaldiscussion"
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"empty file", "", true},
		{"empty disallow", "User-agent: *\nDisallow:\n", true},
		{"disallow avid for all", "User-agent: *\nDisallow: /avid/\n", false},
		{"disallow everything", "User-agent: *\nDisallow: /\n", false},
		{"other path only", "User-agent: *\nDisallow: /admin/\n", true},
		{"rule for another robot", "User-agent: otherbot\nDisallow: /\n", true},
		{"our own group allows, star disallows", "User-agent: *\nDisallow: /\n\nUser-agent: Medi\nAllow: /\n", true},
		{"our own group disallows", "User-agent: medi\nDisallow: /avid\n\nUser-agent: *\nAllow: /\n", false},
		{"longer allow wins", "User-agent: *\nDisallow: /avid/\nAllow: /avid/products/\n", true},
		{"longer disallow wins", "User-agent: *\nAllow: /avid/\nDisallow: /avid/products/all\n", false},
		{"wildcard", "User-agent: *\nDisallow: /avid/*regionaldiscussion\n", false},
		{"anchored end does not match", "User-agent: *\nDisallow: /avid/products/all$\n", true},
		{"grouped agents", "User-agent: a\nUser-agent: *\nDisallow: /avid/\n", false},
		{"comments and case", "# hi\nUSER-AGENT: * # all\nDISALLOW: /avid/ # no\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := robotsAllows(c.body, ua, path); got != c.want {
				t.Errorf("robotsAllows = %v, want %v", got, c.want)
			}
		})
	}
}
