package repack

import (
	"encoding/xml"
	"strings"
	"time"

	"mangareader/internal/model"
)

// comicInfo — запись ComicInfo.xml (обратная схема чтения
// internal/library/comicinfo.go).
type comicInfo struct {
	XMLName     xml.Name `xml:"ComicInfo"`
	Title       string   `xml:"Title,omitempty"`
	Tags        string   `xml:"Tags,omitempty"`
	Characters  string   `xml:"Characters,omitempty"`
	LanguageISO string   `xml:"LanguageISO,omitempty"`
	Format      string   `xml:"Format,omitempty"`
	Writer      string   `xml:"Writer,omitempty"`
	Penciller   string   `xml:"Penciller,omitempty"`
	Publisher   string   `xml:"Publisher,omitempty"`
	Year        int      `xml:"Year,omitempty"`
	Month       int      `xml:"Month,omitempty"`
	Day         int      `xml:"Day,omitempty"`
	PageCount   int      `xml:"PageCount,omitempty"`
	Web         string   `xml:"Web,omitempty"`
}

// languageCodes — обратное соответствие languageNames из internal/library.
var languageCodes = map[string]string{
	"english": "en", "japanese": "ja", "chinese": "zh", "korean": "ko",
	"russian": "ru", "french": "fr", "german": "de", "spanish": "es",
	"italian": "it", "portuguese": "pt", "polish": "pl", "turkish": "tr",
	"ukrainian": "uk", "vietnamese": "vi", "thai": "th", "indonesian": "id",
	"arabic": "ar", "dutch": "nl", "czech": "cs", "hungarian": "hu",
}

// BuildComicInfo формирует ComicInfo.xml по действующим тегам и сведениям
// произведения (обратная схема чтения). Теги типов без поля в ComicInfo
// (parody, circle и другие неизвестные) и языки сверх первого в ComicInfo.xml
// не переносятся: они остаются только в meta.json (первичный носитель), а
// запись их в Tags строкой «тип:имя» порождала бы дубли тегов при повторном
// чтении архива приложением.
func BuildComicInfo(m Metadata) ([]byte, error) {
	ci := comicInfo{
		Title:     m.Title,
		Web:       m.SourceURL,
		PageCount: m.PageCount,
	}
	var (
		tags       []string
		characters []string
		artists    []string
		publishers []string
		categories []string
		language   string
		seen       = map[string]bool{}
	)
	for _, raw := range m.Tags {
		t := model.NewTag(raw.Type, raw.Name)
		if t.Type == "" || t.Name == "" {
			continue
		}
		key := t.Type + "\x00" + t.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		switch t.Type {
		case model.TagTypeTag:
			tags = append(tags, t.Name)
		case model.TagTypeCharacter:
			characters = append(characters, t.Name)
		case model.TagTypeArtist:
			artists = append(artists, t.Name)
		case model.TagTypeGroup:
			publishers = append(publishers, t.Name)
		case model.TagTypeLanguage:
			if language == "" {
				if code, ok := languageCodes[t.Name]; ok {
					language = code
				} else {
					language = t.Name
				}
			}
			// языки сверх первого не переносятся: поле LanguageISO одно,
			// запись в Tags порождала бы дубль при повторном чтении
		case model.TagTypeCategory:
			categories = append(categories, t.Name)
		default:
			// типы без поля в ComicInfo (parody, неизвестные) не
			// переносятся: они остаются в meta.json, запись в Tags
			// порождала бы дубль тега при повторном чтении архива
		}
	}
	ci.Tags = strings.Join(tags, ", ")
	ci.Characters = strings.Join(characters, ", ")
	ci.Writer = strings.Join(artists, ", ")
	ci.Penciller = strings.Join(artists, ", ")
	ci.Publisher = strings.Join(publishers, ", ")
	ci.LanguageISO = language
	ci.Format = strings.Join(categories, ", ")
	if m.Uploaded != 0 {
		u := time.Unix(int64(m.Uploaded), 0).UTC()
		ci.Year, ci.Month, ci.Day = u.Year(), int(u.Month()), u.Day()
	}
	data, err := xml.MarshalIndent(ci, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(data, '\n')...), nil
}
