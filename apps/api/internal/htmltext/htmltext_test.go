package htmltext

import "testing"

func TestToPlain(t *testing.T) {
	for in, want := range map[string]string{
		"<p>One &amp; two</p><p>Three<br>four</p>":  "One & two\n\nThree\nfour",
		"<ul><li>One</li></ul><script>x()</script>": "One",
		"30&nbsp;inches &lt;b&gt; deep \u200b":      "30 inches <b> deep",
		"":                                          "",
	} {
		if got := ToPlain(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}
