package main

import "strings"

// same are spellings that count as the same word.
var same = strings.NewReplacer(" kube  config ", " kubeconfig ", " cube  config ", " kubeconfig ", " end  point ", " endpoint ", " okay ", " ok ",
	" one ", " 1 ", " two ", " 2 ", " three ", " 3 ", " four ", " 4 ", " five ", " 5 ", " ten ", " 10 ")

func words(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(strings.NewReplacer("’", "", "'", "").Replace(s)), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	// P.D.B. and P D B are PDB
	var out []string
	joined := false // the last of out is letters so far
	for _, w := range f {
		one := len(w) == 1 && w[0] >= 'a'
		if one && joined {
			out[len(out)-1] += w
		} else {
			out = append(out, w)
		}
		joined = one
	}
	// each word gets its own spaces, so neighbours can both be replaced
	return strings.Fields(same.Replace(" " + strings.Join(out, "  ") + " "))
}

// word is one step from what was said to what was heard.
type word struct {
	Said  string `json:"said,omitempty"`
	Heard string `json:"heard,omitempty"`
}

// compare lines up what was heard with what was said. Wrong counts words missed, misheard and made up.
func compare(said, heard string) (steps []word, wrong, all int) {
	a, b := words(said), words(heard)
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
	}
	for i := len(a); i >= 0; i-- {
		for j := len(b); j >= 0; j-- {
			switch {
			case i == len(a):
				d[i][j] = len(b) - j
			case j == len(b):
				d[i][j] = len(a) - i
			default:
				c := 1
				if a[i] == b[j] {
					c = 0
				}
				d[i][j] = min(d[i+1][j+1]+c, d[i+1][j]+1, d[i][j+1]+1)
			}
		}
	}
	for i, j := 0, 0; i < len(a) || j < len(b); {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			steps, i, j = append(steps, word{a[i], b[j]}), i+1, j+1
		case i < len(a) && j < len(b) && d[i][j] == d[i+1][j+1]+1:
			steps, i, j = append(steps, word{a[i], b[j]}), i+1, j+1
		case i < len(a) && d[i][j] == d[i+1][j]+1:
			steps, i = append(steps, word{Said: a[i]}), i+1
		default:
			steps, j = append(steps, word{Heard: b[j]}), j+1
		}
	}
	return steps, d[0][0], len(a)
}
