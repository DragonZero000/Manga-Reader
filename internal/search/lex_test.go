package search

import (
	"reflect"
	"testing"
)

// Lex сохраняет исходные границы в рунах, кавычки и ведущий «-».
func TestLex(t *testing.T) {
	s := `english -"ёрш фраза" tag:"tag 1" -`
	toks := Lex(s)
	want := []struct {
		text     string
		start    int
		end      int
		negative bool
		body     string
	}{
		{`english`, 0, 7, false, `english`},
		{`-"ёрш фраза"`, 8, 20, true, `"ёрш фраза"`},
		{`tag:"tag 1"`, 21, 32, false, `tag:"tag 1"`},
		{`-`, 33, 34, false, `-`},
	}
	if len(toks) != len(want) {
		t.Fatalf("токенов %d, want %d: %+v", len(toks), len(want), toks)
	}
	for i, w := range want {
		got := toks[i]
		if got.Text != w.text || got.Start != w.start || got.End != w.end ||
			got.Negative != w.negative || got.Body != w.body {
			t.Errorf("токен %d = %+v, want %+v", i, got, w)
		}
	}
	// пробелы внутри кавычек не делят фразу; незакрытая кавычка — один токен
	if got := Lex(`"english name`); len(got) != 1 || got[0].Text != `"english name` {
		t.Fatalf("незакрытая кавычка: %+v", got)
	}
	if got := Lex("   "); got != nil {
		t.Fatalf("пробелы: %+v", got)
	}
}

func TestTokenFreeNegative(t *testing.T) {
	cases := map[string]bool{
		"-school":       true,
		`-"фраза"`:      true,
		"school":        false,
		"-tag:yuri":     false,
		"-missing:meta": false,
		"-pages:>2":     false,
		"-":             false,
	}
	for in, want := range cases {
		toks := Lex(in)
		if len(toks) != 1 {
			t.Fatalf("Lex(%q) = %+v", in, toks)
		}
		if got := toks[0].FreeNegative(); got != want {
			t.Errorf("FreeNegative(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestTokenTerm(t *testing.T) {
	cases := map[string]string{
		`Ёлка`:          "елка",
		`-"ЁЖИК ФРАЗА"`: "ежик фраза",
	}
	for in, want := range cases {
		if got := Lex(in)[0].Term(); got != want {
			t.Errorf("Term(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCutToken(t *testing.T) {
	s := `english -school -"magic girl" pages:>20`
	toks := Lex(s)
	cases := []struct {
		idx  int
		want string
	}{
		{1, `english -"magic girl" pages:>20`},
		{2, `english -school pages:>20`},
		{3, `english -school -"magic girl"`},
	}
	for _, c := range cases {
		if got := CutToken(s, toks[c.idx]); got != c.want {
			t.Errorf("CutToken(токен %d) = %q, want %q", c.idx, got, c.want)
		}
	}
	if got := CutToken(`school`, Lex(`school`)[0]); got != "" {
		t.Errorf("единственный токен: %q", got)
	}
	// Unicode: границы в рунах, исходный текст сохраняется
	u := `елка -"Ёжик фраза"`
	if got := CutToken(u, Lex(u)[0]); got != `-"Ёжик фраза"` {
		t.Errorf("Unicode: %q", got)
	}
}

func TestLexPositionsRunes(t *testing.T) {
	s := `ё -ё`
	toks := Lex(s)
	if len(toks) != 2 || toks[1].Start != 2 || toks[1].End != 4 {
		t.Fatalf("позиции в рунах: %+v", toks)
	}
	if !reflect.DeepEqual(toks[1].Text, `-ё`) || !toks[1].FreeNegative() {
		t.Fatalf("токен: %+v", toks[1])
	}
}
