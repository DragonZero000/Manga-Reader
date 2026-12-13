package search

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mangareader/internal/model"
)

// MemIndex — индекс поиска в памяти. Поиск — линейный проход по заранее
// подготовленным документам; для библиотек в тысячи произведений этого
// достаточно. Методы безопасны для вызова из разных горутин.
type MemIndex struct {
	mu   sync.RWMutex
	docs map[model.Key]*doc
}

// doc — произведение с подготовленными для поиска данными.
type doc struct {
	g      model.Gallery
	hay    []string           // Normalize: названия, действующие теги, сканлейтор, файл, ID
	tags   map[model.Tag]bool // действующие теги как в model.NewTag (для подсказок)
	scopes [3]tagSet          // теги по областям (индекс — TagScope)
	title  string             // основное и альтернативное название, Normalize
	scan   string             // сканлейтор, Normalize
	types  map[string]bool    // типы действующих тегов (для missing)
}

// tagSet — теги одной области для сравнения.
type tagSet struct {
	ntags map[model.Tag]bool // теги с именем через Normalize
	names map[string]bool    // имена тегов без типа, Normalize
}

func (s *tagSet) add(t model.Tag) {
	if s.ntags == nil {
		s.ntags, s.names = map[model.Tag]bool{}, map[string]bool{}
	}
	s.ntags[normTag(t)] = true
	s.names[Normalize(t.Name)] = true
}

func (s *tagSet) has(t model.Tag) bool {
	t = normTag(t)
	if t.Type == "" {
		return s.names[t.Name]
	}
	return s.ntags[t]
}

var _ Index = (*MemIndex)(nil)

func NewMemIndex() *MemIndex {
	return &MemIndex{docs: map[model.Key]*doc{}}
}

func newDoc(g model.Gallery) *doc {
	d := &doc{g: g, tags: map[model.Tag]bool{}, types: map[string]bool{}}
	add := func(s string) {
		if s = Normalize(strings.TrimSpace(s)); s != "" {
			d.hay = append(d.hay, s)
		}
	}
	add(g.Title)
	add(g.AltTitle)
	for _, tv := range g.TagViews() {
		t := model.NewTag(tv.Type, tv.Name)
		switch tv.Origin {
		case model.OriginHidden:
			d.scopes[ScopeHidden].add(t)
			continue // скрытые не участвуют в словах и подсказках
		case model.OriginCustom:
			d.scopes[ScopeCustom].add(t)
		}
		d.scopes[ScopeEffective].add(t)
		d.tags[t] = true
		d.types[t.Type] = true
		add(t.Name)
		add(t.String())
	}
	add(g.Scanlator)
	add(g.Key.ID)
	if g.ExternalID > 0 {
		add(strconv.FormatInt(g.ExternalID, 10))
	}
	d.title = Normalize(g.Title + "\n" + g.AltTitle)
	d.scan = Normalize(strings.TrimSpace(g.Scanlator))
	return d
}

func (m *MemIndex) Upsert(_ context.Context, g model.Gallery) error {
	d := newDoc(g)
	m.mu.Lock()
	m.docs[g.Key] = d
	m.mu.Unlock()
	return nil
}

func (m *MemIndex) Remove(_ context.Context, k model.Key) error {
	m.mu.Lock()
	delete(m.docs, k)
	m.mu.Unlock()
	return nil
}

// Search возвращает ключи совпавших произведений (с учётом Limit/Offset)
// и общее число совпадений.
func (m *MemIndex) Search(ctx context.Context, q Query) ([]model.Key, int, error) {
	if err := q.Validate(); err != nil {
		return nil, 0, err
	}
	terms := q.Terms // Text — только исходная строка для отображения

	m.mu.RLock()
	var hits []*doc
	for _, d := range m.docs {
		if ctx.Err() != nil {
			m.mu.RUnlock()
			return nil, 0, ctx.Err()
		}
		if d.matchTerms(terms) && d.matchExcludes(q.ExcludeTerms) && d.matchFilters(q.Filters) {
			hits = append(hits, d)
		}
	}
	m.mu.RUnlock()

	sortDocs(hits, q.Sort)
	total := len(hits)
	if q.Offset > 0 {
		hits = hits[min(q.Offset, len(hits)):]
	}
	if q.Limit > 0 && len(hits) > q.Limit {
		hits = hits[:q.Limit]
	}
	keys := make([]model.Key, len(hits))
	for i, d := range hits {
		keys[i] = d.g.Key
	}
	return keys, total, nil
}

// matchTerms: каждое слово — подстрока хотя бы одного поля.
func (d *doc) matchTerms(terms []string) bool {
	for _, t := range terms {
		t = Normalize(t)
		found := false
		for _, h := range d.hay {
			if strings.Contains(h, t) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// matchExcludes: ни один отрицательный термин не должен входить подстрокой
// хотя бы в одно поле (скрытые теги в hay не попадают).
func (d *doc) matchExcludes(excludes []string) bool {
	for _, t := range excludes {
		t = Normalize(t)
		if t == "" {
			continue
		}
		for _, h := range d.hay {
			if strings.Contains(h, t) {
				return false
			}
		}
	}
	return true
}

func (d *doc) matchFilters(filters []Filter) bool {
	for _, f := range filters {
		if !d.match(f) {
			return false
		}
	}
	return true
}

func (d *doc) match(f Filter) bool {
	g := d.g
	v := f.Value
	switch f.Field {
	case FieldTag:
		has := int(v.Scope) < len(d.scopes) && d.scopes[v.Scope].has(v.Tag)
		if f.Op == OpNotHas {
			return !has
		}
		return has
	case FieldMissing:
		var missing bool
		switch v.Text {
		case MissingMeta:
			missing = !g.HasMeta
		case MissingTags:
			missing = len(d.tags) == 0
		default:
			missing = !d.types[v.Text]
		}
		if f.Op == OpNotHas {
			return !missing
		}
		return missing
	case FieldTitle:
		return strings.Contains(d.title, Normalize(v.Text))
	case FieldScanlator:
		if d.scan == "" {
			return false
		}
		want := Normalize(strings.TrimSpace(v.Text))
		if f.Op == OpEq {
			return d.scan == want
		}
		return strings.Contains(d.scan, want)
	case FieldID:
		return cmpNum(g.ExternalID, f)
	case FieldPages:
		return cmpNum(int64(len(g.Pages)), f)
	case FieldFavorites:
		return cmpNum(int64(g.Favorites), f)
	case FieldSize:
		return cmpNum(g.File.Size, f)
	case FieldUploaded:
		return cmpTime(g.Uploaded, f)
	case FieldAdded:
		return cmpTime(g.File.ModTime, f)
	}
	return false
}

// normTag — тег для сравнения: имя через Normalize, тип как есть.
func normTag(t model.Tag) model.Tag { return model.Tag{Type: t.Type, Name: Normalize(t.Name)} }

// cmpNum сравнивает число; нулевое значение (поле отсутствует) не проходит.
func cmpNum(n int64, f Filter) bool {
	if n <= 0 {
		return false
	}
	switch f.Op {
	case OpEq:
		return n == f.Value.Num
	case OpLt:
		return n < f.Value.Num
	case OpGt:
		return n > f.Value.Num
	case OpBetween:
		return n >= f.Value.Num && n <= f.Value.Num2
	}
	return false
}

// cmpTime сравнивает дату; нулевая дата не проходит.
func cmpTime(t time.Time, f Filter) bool {
	if t.IsZero() {
		return false
	}
	switch f.Op {
	case OpLt:
		return t.Before(f.Value.Time)
	case OpGt:
		return t.After(f.Value.Time)
	case OpBetween:
		return !t.Before(f.Value.Time) && !t.After(f.Value.Time2)
	}
	return false
}

// sortDocs упорядочивает результаты; при равенстве — ключ в натуральном порядке.
func sortDocs(ds []*doc, s Sort) {
	sort.SliceStable(ds, func(i, j int) bool { return galleryLess(&ds[i].g, &ds[j].g, s) })
}

// SortGalleries упорядочивает галереи на месте тем же порядком, что и Search
// с такой же сортировкой: пустое значение наименьшее, при равенстве — ключ
// в натуральном порядке. Сортировка стабильная.
func SortGalleries(gs []model.Gallery, s Sort) {
	if s.Field == 0 {
		s = DefaultSort
	}
	sort.SliceStable(gs, func(i, j int) bool { return galleryLess(&gs[i], &gs[j], s) })
}

// galleryLess — общий компаратор движка и SortGalleries.
func galleryLess(a, b *model.Gallery, s Sort) bool {
	if c := compareBy(a, b, s.Field); c != 0 {
		if s.Desc {
			return c > 0
		}
		return c < 0
	}
	return model.NaturalLess(a.Key.ID, b.Key.ID)
}

func compareBy(a, b *model.Gallery, f Field) int {
	switch f {
	case FieldTitle:
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	case FieldID:
		return cmp64(a.ExternalID, b.ExternalID)
	case FieldPages:
		return cmp64(int64(len(a.Pages)), int64(len(b.Pages)))
	case FieldFavorites:
		return cmp64(int64(a.Favorites), int64(b.Favorites))
	case FieldSize:
		return cmp64(a.File.Size, b.File.Size)
	case FieldUploaded:
		return a.Uploaded.Compare(b.Uploaded)
	default: // FieldAdded
		return a.File.ModTime.Compare(b.File.ModTime)
	}
}

func cmp64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// SuggestTags возвращает действующие теги с именем, начинающимся с prefix
// (без учёта регистра), и числом произведений; при заданном типе — только
// этого типа.
func (m *MemIndex) SuggestTags(_ context.Context, tagType, prefix string, limit int) ([]TagCount, error) {
	prefix = Normalize(strings.TrimSpace(prefix))
	tagType = strings.ToLower(strings.TrimSpace(tagType))
	counts := map[model.Tag]int{}
	m.mu.RLock()
	for _, d := range m.docs {
		for t := range d.tags {
			if (tagType == "" || t.Type == tagType) && strings.HasPrefix(Normalize(t.Name), prefix) {
				counts[t]++
			}
		}
	}
	m.mu.RUnlock()

	out := make([]TagCount, 0, len(counts))
	for t, n := range counts {
		out = append(out, TagCount{Tag: t, Count: n})
	}
	// точное имя — раньше остальных префиксных совпадений
	sort.Slice(out, func(i, j int) bool {
		ei, ej := Normalize(out[i].Tag.Name) == prefix, Normalize(out[j].Tag.Name) == prefix
		if ei != ej {
			return ei
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Tag.String() < out[j].Tag.String()
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
