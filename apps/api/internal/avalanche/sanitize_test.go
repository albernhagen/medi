package avalanche

import "testing"

func TestSanitizeHTML(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"plain text", "Wind slabs are likely.", "Wind slabs are likely."},
		{"basic formatting kept", "<p>Avoid <strong>steep</strong> <em>wind-loaded</em> slopes.</p>", "<p>Avoid <strong>steep</strong> <em>wind-loaded</em> slopes.</p>"},
		{"lists kept", "<ul><li>One</li><li>Two</li></ul>", "<ul><li>One</li><li>Two</li></ul>"},
		{"line break", "Line one<br/>Line two", "Line one<br>Line two"},
		{"script removed with its code", "<p>Danger is High.</p><script>alert(1)</script>", "<p>Danger is High.</p>"},
		{"style removed", "<style>p{color:red}</style><p>Low</p>", "<p>Low</p>"},
		{"event handler removed, words kept", `<p onclick="steal()">Considerable danger</p>`, "<p>Considerable danger</p>"},
		{"img with onerror removed", `<p>See photo<img src=x onerror="alert(1)"></p>`, "<p>See photo</p>"},
		{"javascript link loses href, keeps words", `<a href="javascript:alert(1)">read more</a>`, "<a>read more</a>"},
		{"javascript link with odd case", `<a href=" JaVaScRiPt:alert(1)">x</a>`, "<a>x</a>"},
		{"data link removed", `<a href="data:text/html,hi">x</a>`, "<a>x</a>"},
		{"relative link removed", `<a href="/forecasts">x</a>`, "<a>x</a>"},
		{"https link kept", `<a href="https://avalanche.state.co.us/forecasts" target="_blank">CAIC</a>`, `<a href="https://avalanche.state.co.us/forecasts" rel="noopener noreferrer nofollow">CAIC</a>`},
		{"unknown tags dropped, words kept", `<div class="x"><span style="color:red">Moderate</span> above treeline</div>`, "Moderate above treeline"},
		{"iframe removed", `<p>a</p><iframe src="https://evil.example">b</iframe><p>c</p>`, "<p>a</p><p>c</p>"},
		{"embed never closes, words after it kept", `<p>a</p><embed src="https://evil.example"><p>c</p>`, "<p>a</p><p>c</p>"},
		{"entities and special characters kept as words", "<p>Size 1&ndash;2 &amp; &lt;D2&gt; &#8220;quoted&#8221;</p>", "<p>Size 1–2 &amp; &lt;D2&gt; “quoted”</p>"},
		{"unclosed tags closed", "<p><strong>High", "<p><strong>High</strong></p>"},
		{"stray close ignored", "Low</strong> danger", "Low danger"},
		{"empty paragraphs dropped", "<p>a</p><p></p><p>b</p><p></p>", "<p>a</p><p>b</p>"},
		{"comment dropped", "<p>a<!-- hidden --></p>", "<p>a</p>"},
		{"nested script tags", "<script><script>x</script>y</script><p>z</p>", "y<p>z</p>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SanitizeHTML(tt.in); got != tt.want {
				t.Errorf("SanitizeHTML(%q)\n got  %q\n want %q", tt.in, got, tt.want)
			}
		})
	}
}
