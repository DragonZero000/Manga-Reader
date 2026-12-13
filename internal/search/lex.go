package search

import (
	"strings"
	"unicode"
)

// Token — фрагмент строки запроса. Границы Start/End — смещения в рунах
// исходной строки (как CursorTextOffset у поля ввода), End не включается.
// Text сохраняет кавычки и ведущий «-»; незакрытая кавычка закрывается в
// конце строки.
type Token struct {
	Text  string
	Start int
	End   int
	// Negative — ведущий «-» перед непустым телом.
	Negative bool
	// Body — содержимое без ведущего «-».
	Body string
}

// Lex делит строку запроса по пробелам вне кавычек. Тот же разбор используют
// парсер, подсказки и чипы: грамматика кавычек не дублируется.
func Lex(s string) []Token {
	runes := []rune(s)
	var out []Token
	start := -1
	inQuote := false
	for i, r := range runes {
		switch {
		case r == '"':
			inQuote = !inQuote
			if start < 0 {
				start = i
			}
		case unicode.IsSpace(r) && !inQuote:
			if start >= 0 {
				out = append(out, newToken(runes, start, i))
				start = -1
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		out = append(out, newToken(runes, start, len(runes)))
	}
	return out
}

func newToken(runes []rune, start, end int) Token {
	text := string(runes[start:end])
	t := Token{Text: text, Start: start, End: end}
	if len(runes[start:end]) > 1 && runes[start] == '-' {
		t.Negative = true
		t.Body = string(runes[start+1 : end])
	} else {
		t.Body = text
	}
	return t
}

// FreeNegative сообщает, что токен — свободный отрицательный термин
// (`-слово` или `-"фраза"`), а не отрицательный фильтр поля.
func (t Token) FreeNegative() bool {
	if !t.Negative {
		return false
	}
	_, _, isField := splitField(t.Body)
	return !isField
}

// Term — нормализованное тело слова или фразы: кавычки удалены, пробелы по
// краям срезаны, регистр и «ё» приведены к общему виду. Пустая строка —
// токен не даёт термина.
func (t Token) Term() string {
	return Normalize(strings.TrimSpace(unquote(t.Body)))
}

// CutToken убирает токен t из строки s: остальные токены сохраняются как
// есть (кавычки и ведущие «-»), разделители — по одному пробелу. Пустой
// результат — строка была из одного токена.
func CutToken(s string, t Token) string {
	var parts []string
	for _, tok := range Lex(s) {
		if tok.Start == t.Start && tok.End == t.End {
			continue
		}
		parts = append(parts, tok.Text)
	}
	return strings.Join(parts, " ")
}
