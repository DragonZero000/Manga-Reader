// Package repack перепаковывает архивы произведений в ZIP: изображения
// переносятся без изменений, meta.json и ComicInfo.xml заменяются или
// добавляются по действующим тегам произведения.
package repack

import (
	"bytes"
	"encoding/json"
	"fmt"

	"mangareader/internal/model"
)

// Metadata — данные пользовательской версии для записи в meta.json и
// ComicInfo.xml.
type Metadata struct {
	Title     string
	Tags      []model.Tag // действующие теги: оригинал без скрытых плюс свои
	SourceURL string
	PageCount int
	Uploaded  uint32 // Unix-время загрузки; 0 — неизвестно
}

type tagJSON struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// linkFields — поля meta.json с адресом произведения (в порядке чтения).
var linkFields = []string{"url", "source", "link", "source_url", "gallery_url"}

// BuildMetaJSON формирует содержимое meta.json пользовательской версии.
// При наличии исходного файла original (сырой JSON) сохраняются все его поля,
// заменяется только массив tags и, если web-ссылки не было, дописывается url.
// Без исходного файла создаётся минимальный meta.json.
func BuildMetaJSON(original []byte, m Metadata) ([]byte, error) {
	tags := make([]tagJSON, 0, len(m.Tags))
	for _, t := range m.Tags {
		t = model.NewTag(t.Type, t.Name)
		if t.Type == "" || t.Name == "" {
			continue
		}
		tags = append(tags, tagJSON{Type: t.Type, Name: t.Name})
	}
	if len(bytes.TrimSpace(original)) == 0 {
		minimal := struct {
			Title struct {
				English string `json:"english"`
			} `json:"title"`
			Tags []tagJSON `json:"tags"`
			URL  string    `json:"url,omitempty"`
		}{Tags: tags, URL: m.SourceURL}
		minimal.Title.English = m.Title
		return json.Marshal(minimal)
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(original, &obj); err != nil {
		return nil, fmt.Errorf("parsing meta.json: %w", err)
	}
	if obj == nil {
		return nil, fmt.Errorf("parsing meta.json: not a JSON object")
	}
	rawTags, err := json.Marshal(tags)
	if err != nil {
		return nil, err
	}
	obj["tags"] = rawTags
	if m.SourceURL != "" && !hasLink(obj) {
		rawURL, err := json.Marshal(m.SourceURL)
		if err != nil {
			return nil, err
		}
		obj["url"] = rawURL
	}
	return json.Marshal(obj)
}

// hasLink сообщает, есть ли в объекте meta.json корректная web-ссылка хотя бы
// в одном из полей linkFields.
func hasLink(obj map[string]json.RawMessage) bool {
	for _, k := range linkFields {
		raw, ok := obj[k]
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) != nil {
			continue
		}
		if model.WebURL(s) != "" {
			return true
		}
	}
	return false
}
