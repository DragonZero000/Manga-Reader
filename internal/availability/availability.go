// Package availability matches works of the local library against pages
// opened in the built-in browser: normalized page addresses and titles,
// the site blacklist, a thread-safe index snapshot and its settings.
// The package does not depend on Fyne widgets.
package availability

import (
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"mangareader/internal/model"
)

// Значения настроек обозначения наличия.
const (
	StyleIconText = "icon_text"
	StyleIcon     = "icon"

	ClickCard = "card"
	ClickApp  = "app"
)

// Settings — снимок настроек обозначения наличия для браузера.
type Settings struct {
	Show        bool   `json:"show"`
	Style       string `json:"style"`
	CurrentPage bool   `json:"current_page"`
	TitleMatch  bool   `json:"title_match"`
	Click       string `json:"click"`
	// Blacklist — исходный текст «Сайты без обозначения».
	Blacklist string `json:"blacklist,omitempty"`
	// Domains — нормализованные домены чёрного списка (для клиента).
	Domains []string `json:"domains,omitempty"`
	// Label — перевод подписи «В библиотеке» на язык интерфейса.
	Label string `json:"label,omitempty"`
}

// Normalized возвращает настройки с допустимыми значениями по умолчанию и
// пересобранным списком доменов.
func (s Settings) Normalized() Settings {
	if s.Style != StyleIcon {
		s.Style = StyleIconText
	}
	if s.Click != ClickApp {
		s.Click = ClickCard
	}
	domains := ParseBlacklist(s.Blacklist)
	if len(domains) == 0 && len(s.Domains) > 0 {
		domains = ParseBlacklist(strings.Join(s.Domains, " "))
	}
	s.Domains = domains
	return s
}

// BlockedHost сообщает, входит ли хост в чёрный список (сам домен или его
// поддомен).
func (s Settings) BlockedHost(host string) bool {
	host = normalizeHost(host)
	if host == "" {
		return false
	}
	domains := s.Domains
	if domains == nil {
		domains = ParseBlacklist(s.Blacklist)
	}
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// BlockedURL сообщает, входит ли сайт адреса raw в чёрный список.
func (s Settings) BlockedURL(raw string) bool {
	return s.BlockedHost(hostOf(raw))
}

// hostOf достаёт хост из абсолютного URL или строки хоста.
func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		return u.Hostname()
	}
	if i := strings.IndexAny(raw, "/?#"); i >= 0 {
		raw = raw[:i]
	}
	if h, _, err := net.SplitHostPort(raw); err == nil {
		raw = h
	}
	return raw
}

// normalizeHost приводит хост к нижнему регистру и убирает точку в конце.
func normalizeHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	return host
}

// NormalizeURL возвращает канонический ключ адреса для сопоставления:
// схема http/https не входит в ключ (они эквивалентны), хост и схема
// приводятся к нижнему регистру, порт по умолчанию, якорь, завершающий
// слеш пути (кроме корня) и параметры utm_* отбрасываются, оставшиеся
// query-параметры сортируются. Невалидный или не http(s) адрес даёт «».
func NormalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ""
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	hostPort := host
	if port != "" {
		if strings.Contains(host, ":") {
			hostPort = "[" + host + "]"
		}
		hostPort += ":" + port
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		p = strings.TrimSuffix(p, "/")
	}
	query := ""
	if u.RawQuery != "" {
		vals, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return ""
		}
		for k := range vals {
			if strings.HasPrefix(strings.ToLower(k), "utm_") {
				delete(vals, k)
			}
		}
		if encoded := vals.Encode(); encoded != "" {
			query = "?" + encoded
		}
	}
	return hostPort + p + query
}

// NormalizeTitle приводит название к виду для точного сравнения: Unicode-
// нижний регистр, пунктуация и лишние пробелы отбрасываются (разделители
// становятся пробелами). Результат короче 3 рун не участвует в сравнении.
func NormalizeTitle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		} else {
			space = true
		}
	}
	out := b.String()
	if utf8.RuneCountInString(out) < 3 {
		return ""
	}
	return out
}

// ParseBlacklist разбирает список доменов: записи разделяются пробелами и
// переводами строк, сравниваются без учёта регистра; из URL берётся хост,
// ведущая «*.» отбрасывается. Невалидные записи игнорируются.
func ParseBlacklist(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, token := range strings.Fields(text) {
		h := blacklistEntry(token)
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// blacklistEntry возвращает нормализованный домен записи или «».
func blacklistEntry(token string) string {
	t := strings.TrimSpace(strings.ToLower(token))
	if t == "" {
		return ""
	}
	var host string
	if strings.Contains(t, "://") {
		u, err := url.Parse(t)
		if err != nil || u.Host == "" {
			return ""
		}
		host = u.Hostname()
	} else {
		if i := strings.IndexAny(t, "/?#"); i >= 0 {
			t = t[:i]
		}
		host = t
	}
	host = strings.TrimPrefix(host, "*.")
	host = strings.TrimPrefix(host, ".")
	host = strings.TrimSuffix(host, ".")
	if !validDomain(host) {
		return ""
	}
	return host
}

// validDomain проверяет доменное имя: минимум две метки из ASCII-букв,
// цифр и дефиса, метка не начинается и не заканчивается дефисом.
func validDomain(host string) bool {
	if host == "" || len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
				continue
			}
			return false
		}
	}
	return true
}

// Entry — произведение в индексе наличия.
type Entry struct {
	Key   string `json:"key"`
	URL   string `json:"url,omitempty"`
	Title string `json:"title"`
}

// Works — компактный снимок индекса для клиента браузера.
type Works struct {
	Version int64             `json:"version"`
	URLs    map[string]string `json:"urls"`
	Titles  map[string]string `json:"titles"`
	Keys    map[string]string `json:"keys"`
}

// State — состояние для опроса: версия индекса и текущие настройки.
type State struct {
	Version  int64    `json:"version"`
	Settings Settings `json:"settings"`
}

// Service — потокобезопасный индекс наличия произведений в библиотеке.
type Service struct {
	mu         sync.RWMutex
	version    int64
	urls       map[string]string
	titles     map[string]string
	works      map[string]Entry
	settings   Settings
	settingsFn func() Settings
}

// NewService создаёт пустой сервис наличия.
func NewService() *Service {
	return &Service{
		urls:   map[string]string{},
		titles: map[string]string{},
		works:  map[string]Entry{},
		settings: Settings{
			Show:        true,
			Style:       StyleIconText,
			CurrentPage: true,
			Click:       ClickCard,
		},
	}
}

// Update перестраивает индекс из текущего списка галерей. Версия
// увеличивается только при изменении содержимого индекса.
func (s *Service) Update(galleries []model.Gallery) bool {
	gs := make([]model.Gallery, len(galleries))
	copy(gs, galleries)
	sort.SliceStable(gs, func(i, j int) bool {
		return gs[i].Key.String() < gs[j].Key.String()
	})

	urls := make(map[string]string, len(gs))
	titles := make(map[string]string, len(gs))
	works := make(map[string]Entry, len(gs))
	for _, g := range gs {
		key := g.Key.String()
		if key == "" {
			continue
		}
		normURL := NormalizeURL(g.SourceURL)
		title := strings.TrimSpace(g.Title)
		if title == "" {
			title = strings.TrimSpace(g.AltTitle)
		}
		if title == "" {
			title = g.Key.ID
		}
		if _, ok := works[key]; !ok {
			works[key] = Entry{Key: key, URL: normURL, Title: title}
		}
		if normURL != "" {
			if _, exists := urls[normURL]; !exists {
				urls[normURL] = key
			}
		}
		for _, raw := range []string{g.Title, g.AltTitle} {
			if t := NormalizeTitle(raw); t != "" {
				if _, exists := titles[t]; !exists {
					titles[t] = key
				}
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if sameIndex(s.urls, urls) && sameIndex(s.titles, titles) && sameWorks(s.works, works) {
		return false
	}
	s.version++
	s.urls, s.titles, s.works = urls, titles, works
	return true
}

func sameIndex(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func sameWorks(a, b map[string]Entry) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// Version — текущая версия индекса (монотонный счётчик).
func (s *Service) Version() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.version
}

// SetSettings сохраняет снимок настроек (если не задан провайдер).
func (s *Service) SetSettings(v Settings) {
	s.mu.Lock()
	s.settings = v.Normalized()
	s.mu.Unlock()
}

// SetSettingsProvider задаёт источник актуальных настроек (nil — снимок).
// Провайдер вызывается при каждом запросе состояния.
func (s *Service) SetSettingsProvider(fn func() Settings) {
	s.mu.Lock()
	s.settingsFn = fn
	s.mu.Unlock()
}

// Settings возвращает актуальные настройки обозначения наличия.
func (s *Service) Settings() Settings {
	s.mu.RLock()
	fn := s.settingsFn
	st := s.settings
	s.mu.RUnlock()
	if fn != nil {
		st = fn()
	}
	return st.Normalized()
}

// State возвращает версию индекса и настройки для опроса.
func (s *Service) State() State {
	return State{Version: s.Version(), Settings: s.Settings()}
}

// LookupURL ищет произведение по нормализованному адресу.
func (s *Service) LookupURL(raw string) (string, bool) {
	norm := NormalizeURL(raw)
	if norm == "" {
		return "", false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, ok := s.urls[norm]
	return key, ok
}

// LookupTitle ищет произведение по нормализованному названию.
func (s *Service) LookupTitle(text string) (string, bool) {
	norm := NormalizeTitle(text)
	if norm == "" {
		return "", false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, ok := s.titles[norm]
	return key, ok
}

// Lookup сопоставляет URL (приоритет) и затем название.
func (s *Service) Lookup(rawURL, text string) (string, bool) {
	if key, ok := s.LookupURL(rawURL); ok {
		return key, true
	}
	return s.LookupTitle(text)
}

// OpenTarget проверяет ключ по текущему индексу и возвращает произведение.
func (s *Service) OpenTarget(key string) (Entry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.works[key]
	return e, ok
}

// Works возвращает копию снимка индекса для клиента браузера.
func (s *Service) Works() Works {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Works{
		Version: s.version,
		URLs:    make(map[string]string, len(s.urls)),
		Titles:  make(map[string]string, len(s.titles)),
		Keys:    make(map[string]string, len(s.works)),
	}
	for k, v := range s.urls {
		out.URLs[k] = v
	}
	for k, v := range s.titles {
		out.Titles[k] = v
	}
	for k, e := range s.works {
		out.Keys[k] = e.Title
	}
	return out
}
