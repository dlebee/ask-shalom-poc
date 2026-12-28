package backend

import "testing"

func TestOutside(t *testing.T) {
	for s, want := range map[string]bool{
		`<script src="https://cdn.example/x.js"></script>`: true,
		`<img src='chart.png'>`:                            true,
		`<img src="data:image/png;base64,AA">`:             false,
		`<link rel="stylesheet" href="style.css">`:         true,
		`<a href="https://example.com">x</a>`:              false,
		`<script>const a = 1</script><style>a{}</style>`:   false,
	} {
		if got := outside.MatchString(s); got != want {
			t.Errorf("%s: %v", s, got)
		}
	}
}
