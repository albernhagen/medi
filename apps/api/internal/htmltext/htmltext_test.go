package htmltext

import "testing"

func TestToText_KeepsTheWordsAndLinesAndDecodesEntities(t *testing.T) {
	for in, want := range map[string]string{
		"<p>Cracks &gt; 10 feet &amp; a loud <em>whumpf</em>.</p><p>Turned back.</p>": "Cracks > 10 feet & a loud whumpf.\n\nTurned back.",
		"One<br>Two<br/>Three":                                  "One\nTwo\nThree",
		"Slopes <30 degrees &#60;b&#62;only&#60;/b&#62;":        "Slopes <30 degrees <b>only</b>",
		"<script>alert(1)</script><a href=\"x\">Link</a>\u200b": "Link",
		"No HTML,\r\ntwo lines":                                 "No HTML,\ntwo lines",
		"<p> </p>":                                              "",
	} {
		if got := ToText(in); got != want {
			t.Errorf("ToText(%q) = %q, want %q", in, got, want)
		}
	}
}
