package search

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"mangareader/internal/model"
)

func mustParse(t *testing.T, s string) Query {
	t.Helper()
	q, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return q
}

func parseErr(t *testing.T, s string) *ParseError {
	t.Helper()
	_, err := Parse(s)
	var pe *ParseError
	if !errors.As(err, &pe) {
		t.Fatalf("Parse(%q): ожидалась ParseError, получено %v", s, err)
	}
	return pe
}

func TestParseWords(t *testing.T) {
	cases := map[string][]string{
		"english  Name":      {"english", "name"},
		`"english name" tag`: {"english name", "tag"},
		"re:zero":            {"re:zero"},
		`""  x`:              {"x"},
		`"Re:Zero kara"`:     {"re:zero kara"},
		"  ":                 nil,
		`title_like:Школа`:   {"title_like:школа"},
		`Ёлка`:               {"елка"}, // Normalize: регистр и ё → е,
		`"незакрытая фраза`:  {"незакрытая фраза"},
	}
	for s, want := range cases {
		q := mustParse(t, s)
		if !reflect.DeepEqual(q.Terms, want) {
			t.Errorf("Parse(%q).Terms = %q, want %q", s, q.Terms, want)
		}
		if len(q.Filters) != 0 {
			t.Errorf("Parse(%q): лишние фильтры %v", s, q.Filters)
		}
	}
}

func TestParseTags(t *testing.T) {
	q := mustParse(t, `tag:"tag 1" Artist:"Artist 1" -tag:"tag 3" language:japanese`)
	want := []Filter{
		{FieldTag, OpHas, Value{Tag: model.Tag{Name: "tag 1"}}},
		{FieldTag, OpHas, Value{Tag: model.NewTag("artist", "artist 1")}},
		{FieldTag, OpNotHas, Value{Tag: model.Tag{Name: "tag 3"}}},
		{FieldTag, OpHas, Value{Tag: model.NewTag("language", "japanese")}},
	}
	if !reflect.DeepEqual(q.Filters, want) {
		t.Fatalf("фильтры:\n got %+v\nwant %+v", q.Filters, want)
	}
	// незакрытая кавычка закрывается в конце строки
	q = mustParse(t, `tag:"tag 1`)
	if len(q.Filters) != 1 || q.Filters[0].Value.Tag.Name != "tag 1" {
		t.Fatalf("незакрытая кавычка: %+v", q.Filters)
	}
}

func TestParseTagScopes(t *testing.T) {
	q := mustParse(t, `Custom-Tag:"My  Fav" hidden-tag:yuri -custom-tag:"my fav" -HIDDEN-TAG:x`)
	want := []Filter{
		{FieldTag, OpHas, Value{Tag: model.Tag{Name: "my fav"}, Scope: ScopeCustom}},
		{FieldTag, OpHas, Value{Tag: model.Tag{Name: "yuri"}, Scope: ScopeHidden}},
		{FieldTag, OpNotHas, Value{Tag: model.Tag{Name: "my fav"}, Scope: ScopeCustom}},
		{FieldTag, OpNotHas, Value{Tag: model.Tag{Name: "x"}, Scope: ScopeHidden}},
	}
	if !reflect.DeepEqual(q.Filters, want) {
		t.Fatalf("фильтры:\n got %+v\nwant %+v", q.Filters, want)
	}
	if len(q.Terms) != 0 {
		t.Fatalf("лишние слова: %q", q.Terms)
	}
	// обычные поля тегов — действующие теги
	if f := mustParse(t, "tag:x").Filters[0]; f.Value.Scope != ScopeEffective {
		t.Fatalf("tag: область %v", f.Value.Scope)
	}
	if pe := parseErr(t, `custom-tag:""`); pe.Reason.Code != ReasonNoValue {
		t.Fatalf("пустое значение: %v", pe.Reason.Code)
	}
}

func TestParseExcludes(t *testing.T) {
	cases := []struct {
		in      string
		terms   []string
		exepts  []string
		filters int
	}{
		{"english -school", []string{"english"}, []string{"school"}, 0},
		{`-"english name" tag`, []string{"tag"}, []string{"english name"}, 0},
		{"-Ёлка", nil, []string{"елка"}, 0},
		{`-""  x`, []string{"x"}, nil, 0},
		{"english -school -magic pages:>20", []string{"english"}, []string{"school", "magic"}, 1},
		{"-", []string{"-"}, nil, 0}, // одиночный «-» — обычное слово
		{"-tag:yuri -school", nil, []string{"school"}, 1},
		{"-missing:meta -school", nil, []string{"school"}, 1},
	}
	for _, c := range cases {
		q := mustParse(t, c.in)
		if !reflect.DeepEqual(q.Terms, c.terms) {
			t.Errorf("Parse(%q).Terms = %q, want %q", c.in, q.Terms, c.terms)
		}
		if !reflect.DeepEqual(q.ExcludeTerms, c.exepts) {
			t.Errorf("Parse(%q).ExcludeTerms = %q, want %q", c.in, q.ExcludeTerms, c.exepts)
		}
		if len(q.Filters) != c.filters {
			t.Errorf("Parse(%q): фильтров %d, want %d", c.in, len(q.Filters), c.filters)
		}
	}
}

func TestParseCombined(t *testing.T) {
	q := mustParse(t, "school pages:>20 language:japanese")
	if !reflect.DeepEqual(q.Terms, []string{"school"}) || len(q.Filters) != 2 {
		t.Fatalf("got terms=%q filters=%+v", q.Terms, q.Filters)
	}
	if q.Filters[0] != (Filter{FieldPages, OpGt, Value{Num: 20}}) {
		t.Errorf("pages: %+v", q.Filters[0])
	}
	if q.Text != "school pages:>20 language:japanese" {
		t.Errorf("Text = %q", q.Text)
	}
}

func TestParseNumbers(t *testing.T) {
	cases := map[string]Filter{
		"pages:>20":          {FieldPages, OpGt, Value{Num: 20}},
		"pages:<5":           {FieldPages, OpLt, Value{Num: 5}},
		"pages:>=20":         {FieldPages, OpGt, Value{Num: 19}},
		"pages:<=20":         {FieldPages, OpLt, Value{Num: 21}},
		"pages:20":           {FieldPages, OpEq, Value{Num: 20}},
		"PAGES:10..50":       {FieldPages, OpBetween, Value{Num: 10, Num2: 50}},
		"favorites:100..500": {FieldFavorites, OpBetween, Value{Num: 100, Num2: 500}},
		"favorites:806":      {FieldFavorites, OpBetween, Value{Num: 806, Num2: 806}},
		"id:535147":          {FieldID, OpEq, Value{Num: 535147}},
		"size:>1,5mb":        {FieldSize, OpGt, Value{Num: 1572864}},
		"size:<10MB":         {FieldSize, OpLt, Value{Num: 10 << 20}},
		"size:500k":          {FieldSize, OpBetween, Value{Num: 500 << 10, Num2: 500 << 10}},
		"size:>2.5g":         {FieldSize, OpGt, Value{Num: 2684354560}},
		"size:>100":          {FieldSize, OpGt, Value{Num: 100}},
	}
	for s, want := range cases {
		q := mustParse(t, s)
		if len(q.Filters) != 1 || q.Filters[0] != want {
			t.Errorf("Parse(%q) = %+v, want %+v", s, q.Filters, want)
		}
	}
}

func TestParseDates(t *testing.T) {
	utc := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	ns := time.Nanosecond
	cases := map[string]Filter{
		"uploaded:2024":             {FieldUploaded, OpBetween, Value{Time: utc(2024, 1, 1), Time2: utc(2025, 1, 1).Add(-ns)}},
		"uploaded:>2024-06":         {FieldUploaded, OpGt, Value{Time: utc(2024, 7, 1).Add(-ns)}},
		"uploaded:<2024-06-15":      {FieldUploaded, OpLt, Value{Time: utc(2024, 6, 15)}},
		"uploaded:>=2024":           {FieldUploaded, OpGt, Value{Time: utc(2024, 1, 1).Add(-ns)}},
		"uploaded:<=2024-02":        {FieldUploaded, OpLt, Value{Time: utc(2024, 3, 1)}},
		"uploaded:2024-01..2024-03": {FieldUploaded, OpBetween, Value{Time: utc(2024, 1, 1), Time2: utc(2024, 4, 1).Add(-ns)}},
	}
	for s, want := range cases {
		q := mustParse(t, s)
		if len(q.Filters) != 1 || !reflect.DeepEqual(q.Filters[0], want) {
			t.Errorf("Parse(%q) = %+v, want %+v", s, q.Filters, want)
		}
	}
	q := mustParse(t, "added:2026-09")
	if f := q.Filters[0]; f.Value.Time.Location() != time.Local || f.Value.Time.Day() != 1 {
		t.Errorf("added в местном времени: %+v", f.Value.Time)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]ReasonCode{
		"-pages:>2":           ReasonNegationTagsOnly,
		"pages:>много":        ReasonNotNumber,
		"pages:":              ReasonNoValue,
		`tag:""`:              ReasonNoValue,
		"uploaded:2024-13":    ReasonBadDate,
		"uploaded:24":         ReasonBadDate,
		"pages:50..10":        ReasonBadRange,
		"id:>5":               ReasonIDExactOnly,
		"size:>lots":          ReasonBadSize,
		"uploaded:2025..2024": ReasonBadDateRange,
	}
	for s, want := range cases {
		pe := parseErr(t, s)
		if pe.Token != s || pe.Reason.Code != want {
			t.Errorf("Parse(%q): причина %q (фрагмент %q), ожидалась %q", s, pe.Reason.Code, pe.Token, want)
		}
	}
	if pe := parseErr(t, "school pages:>много tag:x"); pe.Token != "pages:>много" || !reflect.DeepEqual(pe.Reason.Args, []any{"много"}) {
		t.Errorf("фрагмент ошибки: %q, параметры %v", pe.Token, pe.Reason.Args)
	}
	if got := parseErr(t, "pages:").Error(); got != `"pages:": no value specified` {
		t.Errorf("текст ошибки: %q", got)
	}
}

func TestParseMissing(t *testing.T) {
	q := mustParse(t, `Missing:Artist -missing:META missing:tags -Missing:"tag"`)
	want := []Filter{
		{FieldMissing, OpHas, Value{Text: "artist"}},
		{FieldMissing, OpNotHas, Value{Text: "meta"}},
		{FieldMissing, OpHas, Value{Text: "tags"}},
		{FieldMissing, OpNotHas, Value{Text: "tag"}},
	}
	if !reflect.DeepEqual(q.Filters, want) {
		t.Errorf("фильтры %+v, want %+v", q.Filters, want)
	}
	pe := parseErr(t, "missing:title")
	if pe.Token != "missing:title" || pe.Reason.Code != ReasonUnknownValue || !reflect.DeepEqual(pe.Reason.Args, []any{"title"}) {
		t.Errorf("missing:title: %+v", pe)
	}
	if pe := parseErr(t, "-missing:"); pe.Reason.Code != ReasonNoValue {
		t.Errorf("-missing: %+v", pe)
	}
	f := Filter{Field: FieldMissing, Op: OpEq, Value: Value{Text: "meta"}}
	q = NewQuery()
	q.Filters = []Filter{f}
	if err := q.Validate(); err == nil {
		t.Error("операция OpEq для missing допустима")
	}
}
