package search

import (
	"strings"

	"mangareader/internal/model"
)

// SuggestContext — контекст подсказки тега в строке запроса: текущий токен у
// курсора, ведущее отрицание, допустимый тип и префикс имени.
type SuggestContext struct {
	Start, End int    // диапазон токена в рунах (End не включается)
	Negative   bool   // токен начинается с «-»
	Type       string // явный тип из поля; "" — любой
	Prefix     string // нормализованный префикс имени без кавычек
	Free       bool   // свободный ввод: подсказка станет «тип:"имя"»
	Filtered   bool   // явное поле тега (tag:, artist:, ...)
}

// AnalyzeSuggestion определяет, можно ли показать подсказки для токена у
// курсора. Поддерживаются свободный ввод и поля тегов tag, artist, group,
// parody, character, language, category (в том числе с ведущим «-»).
// Специальные поля (custom-tag, hidden-tag, pages, ...) подсказок не дают.
func AnalyzeSuggestion(text string, cursor int) (SuggestContext, bool) {
	var tok Token
	found := false
	for _, t := range Lex(text) {
		if t.Start <= cursor && cursor <= t.End {
			tok, found = t, true
			break
		}
	}
	if !found {
		return SuggestContext{}, false
	}
	c := SuggestContext{Start: tok.Start, End: tok.End, Negative: tok.Negative}
	name, value, isField := splitField(tok.Body)
	if isField {
		typ, ok := tagSuggestionType(name)
		if !ok {
			return SuggestContext{}, false
		}
		c.Filtered, c.Type = true, typ
		c.Prefix = suggestionPrefix(value)
	} else {
		c.Free = true
		c.Prefix = suggestionPrefix(tok.Body)
	}
	if c.Prefix == "" {
		return SuggestContext{}, false
	}
	return c, true
}

// tagSuggestionType — тип тега для поля строки запроса; ok — поле даёт
// подсказки действующих тегов.
func tagSuggestionType(name string) (string, bool) {
	fp, known := queryFields[name]
	if !known || !fp.isTag || fp.scope != ScopeEffective {
		return "", false
	}
	return fp.tagType, true
}

// suggestionPrefix — нормализованный префикс имени из значения токена.
func suggestionPrefix(v string) string {
	return Normalize(strings.TrimSpace(unquote(v)))
}

// Replace заменяет текущий токен выражением «тип:"имя"» (с ведущим «-») и
// возвращает новую строку и позицию курсора после выражения.
func (c SuggestContext) Replace(text string, tag model.Tag) (string, int) {
	expr := TagQuery(tag.Type, tag.Name)
	if c.Negative {
		expr = "-" + expr
	}
	runes := []rune(text)
	start, end := c.Start, c.End
	if start < 0 || start > len(runes) {
		start = len(runes)
	}
	if end < start || end > len(runes) {
		end = start
	}
	out := string(runes[:start]) + expr + string(runes[end:])
	return out, start + len([]rune(expr))
}
