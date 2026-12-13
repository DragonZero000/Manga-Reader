package search

import (
	"testing"

	"mangareader/internal/model"
)

func TestAnalyzeSuggestion(t *testing.T) {
	cases := []struct {
		text   string
		cursor int
		want   SuggestContext
		ok     bool
	}{
		{`english ali pages:>20`, 11, SuggestContext{Start: 8, End: 11, Prefix: "ali", Free: true}, true},
		{`artist:al`, 9, SuggestContext{Start: 0, End: 9, Prefix: "al", Type: "artist", Filtered: true}, true},
		{`-sch`, 4, SuggestContext{Start: 0, End: 4, Prefix: "sch", Negative: true, Free: true}, true},
		{`-artist:al`, 10, SuggestContext{Start: 0, End: 10, Prefix: "al", Negative: true, Type: "artist", Filtered: true}, true},
		{`-"magic`, 7, SuggestContext{Start: 0, End: 7, Prefix: "magic", Negative: true, Free: true}, true},
		{`tag:"tag 1"`, 11, SuggestContext{Start: 0, End: 11, Prefix: "tag 1", Filtered: true}, true},
		{`re:zero`, 7, SuggestContext{Start: 0, End: 7, Prefix: "re:zero", Free: true}, true},
		{`english `, 8, SuggestContext{}, false}, // курсор вне токена
		{`custom-tag:fa`, 13, SuggestContext{}, false},
		{`hidden-tag:fa`, 13, SuggestContext{}, false},
		{`pages:2`, 7, SuggestContext{}, false},
		{`title:eng`, 9, SuggestContext{}, false},
		{`-`, 1, SuggestContext{Start: 0, End: 1, Prefix: "-", Free: true}, true},
	}
	for _, c := range cases {
		got, ok := AnalyzeSuggestion(c.text, c.cursor)
		if ok != c.ok || got != c.want {
			t.Errorf("AnalyzeSuggestion(%q, %d) = %+v, %v; want %+v, %v", c.text, c.cursor, got, ok, c.want, c.ok)
		}
	}
}

func TestSuggestReplace(t *testing.T) {
	cases := []struct {
		text   string
		cursor int
		tag    model.Tag
		want   string
		pos    int
	}{
		{`english ali pages:>20`, 11, model.NewTag("character", "alice"), `english character:"alice" pages:>20`, 25},
		{`english ali`, 11, model.NewTag("tag", "school"), `english tag:"school"`, 20},
		{`-sch`, 4, model.NewTag("tag", "school"), `-tag:"school"`, 13},
		{`tag:al`, 6, model.NewTag("artist", "alice"), `artist:"alice"`, 14},
		{`artist:al`, 9, model.NewTag("artist", "alice"), `artist:"alice"`, 14},
		{`tag:"tag 1"`, 11, model.NewTag("tag", "tag 2"), `tag:"tag 2"`, 11},
	}
	for _, c := range cases {
		ctx, ok := AnalyzeSuggestion(c.text, c.cursor)
		if !ok {
			t.Fatalf("AnalyzeSuggestion(%q) не нашёл контекст", c.text)
		}
		got, pos := ctx.Replace(c.text, c.tag)
		if got != c.want || pos != c.pos {
			t.Errorf("Replace(%q) = %q (курсор %d), want %q (%d)", c.text, got, pos, c.want, c.pos)
		}
	}
}

func TestSuggestReplaceKeepsOtherText(t *testing.T) {
	ctx, ok := AnalyzeSuggestion(`school "english name" -h`, 24)
	if !ok || !ctx.Negative || ctx.Prefix != "h" {
		t.Fatalf("контекст: %+v, %v", ctx, ok)
	}
	got, _ := ctx.Replace(`school "english name" -h`, model.NewTag("tag", "hello"))
	if want := `school "english name" -tag:"hello"`; got != want {
		t.Errorf("Replace = %q, want %q", got, want)
	}
}
