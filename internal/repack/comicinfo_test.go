package repack

import (
	"encoding/xml"
	"strings"
	"testing"

	"mangareader/internal/model"
)

func TestBuildComicInfo(t *testing.T) {
	data, err := BuildComicInfo(Metadata{
		Title:     "My Title",
		SourceURL: "https://site.example/g/1/",
		PageCount: 12,
		Uploaded:  1728950787,
		Tags: []model.Tag{
			tag("category", "doujinshi"),
			tag("language", "japanese"),
			tag("language", "english"),
			tag("tag", "tag 1"),
			tag("tag", "tag 2"),
			tag("character", "Alice"),
			tag("artist", "Artist 1"),
			tag("group", "Group 1"),
			tag("parody", "Parody 1"),
			tag("circle", "X"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var ci struct {
		Title       string `xml:"Title"`
		Tags        string `xml:"Tags"`
		Characters  string `xml:"Characters"`
		LanguageISO string `xml:"LanguageISO"`
		Format      string `xml:"Format"`
		Writer      string `xml:"Writer"`
		Penciller   string `xml:"Penciller"`
		Publisher   string `xml:"Publisher"`
		PageCount   int    `xml:"PageCount"`
		Web         string `xml:"Web"`
		Year        int    `xml:"Year"`
		Month       int    `xml:"Month"`
		Day         int    `xml:"Day"`
	}
	if err := xml.Unmarshal(data, &ci); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	if ci.Title != "My Title" || ci.Web != "https://site.example/g/1/" || ci.PageCount != 12 {
		t.Errorf("основные поля: %+v", ci)
	}
	if ci.Tags != "tag 1, tag 2" {
		t.Errorf("Tags = %q", ci.Tags)
	}
	if ci.Characters != "alice" || ci.Writer != "artist 1" || ci.Publisher != "group 1" ||
		ci.LanguageISO != "ja" || ci.Format != "doujinshi" {
		t.Errorf("поля тегов: %+v", ci)
	}
	if ci.Penciller != "artist 1" {
		t.Errorf("Penciller = %q", ci.Penciller)
	}
	if ci.Year != 2024 || ci.Month != 10 || ci.Day != 15 {
		t.Errorf("дата: %+v", ci)
	}
	if !strings.HasPrefix(string(data), xml.Header) {
		t.Errorf("нет XML-заголовка: %s", data)
	}
}

func TestBuildComicInfoLanguageFallback(t *testing.T) {
	data, err := BuildComicInfo(Metadata{Tags: []model.Tag{tag("language", "klingon")}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<LanguageISO>klingon</LanguageISO>") {
		t.Errorf("неизвестный язык: %s", data)
	}
}
