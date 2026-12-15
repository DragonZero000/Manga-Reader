package repack

import (
	"archive/zip"
	"encoding/json"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mangareader/internal/model"
)

func tag(typ, name string) model.Tag { return model.NewTag(typ, name) }

func TestBuildMetaJSONPreservesFields(t *testing.T) {
	raw := []byte(`{"id":"535147","title":{"english":"Name","japanese":"名前"},"upload_date":1728950787,"scanlator":"grp","extra":{"x":1},"tags":[{"id":1,"type":"tag","name":"old"}]}`)
	m := Metadata{
		Title:     "Name",
		Tags:      []model.Tag{tag("tag", "tag 1"), tag("character", "Alice")},
		SourceURL: "https://site.example/g/535147/",
	}
	got, err := BuildMetaJSON(raw, m)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(got, &obj); err != nil {
		t.Fatal(err)
	}
	// прочие поля сохранены как есть (включая строковый id и вложенные объекты)
	for field, want := range map[string]string{
		"id":          `"535147"`,
		"title":       `{"english":"Name","japanese":"名前"}`,
		"upload_date": `1728950787`,
		"scanlator":   `"grp"`,
		"extra":       `{"x":1}`,
	} {
		if got := strings.TrimSpace(string(obj[field])); got != want {
			t.Errorf("поле %s = %s, ожидалось %s", field, got, want)
		}
	}
	var tags []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(obj["tags"], &tags); err != nil {
		t.Fatal(err)
	}
	wantTags := []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}{{"tag", "tag 1"}, {"character", "alice"}}
	if !reflect.DeepEqual(tags, wantTags) {
		t.Errorf("теги: %+v", tags)
	}
	if got := string(obj["url"]); got != `"https://site.example/g/535147/"` {
		t.Errorf("url = %s", got)
	}
}

func TestBuildMetaJSONKeepsExistingLink(t *testing.T) {
	raw := []byte(`{"source":"https://other.example/g/1/","tags":[]}`)
	got, err := BuildMetaJSON(raw, Metadata{Tags: []model.Tag{tag("tag", "x")}, SourceURL: "https://site.example/g/1/"})
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(got, &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["url"]; ok {
		t.Errorf("url дописан при наличии source: %s", got)
	}
	if got := string(obj["source"]); got != `"https://other.example/g/1/"` {
		t.Errorf("source изменён: %s", got)
	}
}

func TestBuildMetaJSONMinimal(t *testing.T) {
	got, err := BuildMetaJSON(nil, Metadata{
		Title:     "My Title",
		Tags:      []model.Tag{tag("character", "Alice"), tag("tag", "x")},
		SourceURL: "https://site.example/g/7/",
	})
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Title struct {
			English string `json:"english"`
		} `json:"title"`
		Tags []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"tags"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(got, &v); err != nil {
		t.Fatal(err)
	}
	if v.Title.English != "My Title" || v.URL != "https://site.example/g/7/" || len(v.Tags) != 2 ||
		v.Tags[0].Type != "character" || v.Tags[0].Name != "alice" {
		t.Fatalf("минимальный meta.json: %s", got)
	}
	// без ссылки поле url не пишется
	got, err = BuildMetaJSON(nil, Metadata{Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), `"url"`) || !strings.Contains(string(got), `"tags":[]`) {
		t.Fatalf("без ссылки: %s", got)
	}
}

func TestBuildMetaJSONFromReferenceArchive(t *testing.T) {
	zr, err := zip.OpenReader(filepath.Join("..", "..", "testdata", "example.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var raw []byte
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "meta.json") {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, _ = io.ReadAll(rc)
			rc.Close()
		}
	}
	if len(raw) == 0 {
		t.Fatal("в эталонном архиве нет meta.json")
	}
	got, err := BuildMetaJSON(raw, Metadata{
		Title:     "english name",
		Tags:      []model.Tag{tag("tag", "tag 1"), tag("tag", "tag 3"), tag("character", "alice")},
		SourceURL: "https://site.example/g/535147/",
	})
	if err != nil {
		t.Fatal(err)
	}
	var obj struct {
		ID        int64                              `json:"id"`
		Title     struct{ English, Japanese string } `json:"title"`
		Scanlator string                             `json:"scanlator"`
		URL       string                             `json:"url"`
		Tags      []struct{ Type, Name string }      `json:"tags"`
	}
	if err := json.Unmarshal(got, &obj); err != nil {
		t.Fatal(err)
	}
	if obj.ID != 535147 || obj.Title.English != "english name" || obj.Title.Japanese != "japanease name" ||
		obj.URL != "https://site.example/g/535147/" || len(obj.Tags) != 3 {
		t.Fatalf("meta.json эталонного архива: %s", got)
	}
}

func TestBuildMetaJSONInvalid(t *testing.T) {
	if _, err := BuildMetaJSON([]byte("{broken"), Metadata{}); err == nil {
		t.Fatal("ожидалась ошибка разбора")
	}
	if _, err := BuildMetaJSON([]byte("null"), Metadata{}); err == nil {
		t.Fatal("ожидалась ошибка для null")
	}
}
