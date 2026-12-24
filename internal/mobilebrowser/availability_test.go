package mobilebrowser

import (
	"encoding/json"
	"testing"

	"mangareader/internal/availability"
	"mangareader/internal/model"
)

func TestAvailabilityJSON(t *testing.T) {
	svc := availability.NewService()
	svc.Update([]model.Gallery{
		{Key: model.LocalKey("a.zip"), Title: "Ашенная Корона", SourceURL: "https://site.example/g/1/"},
	})
	var opened string
	SetAvailability(svc, func(key string) error { opened = key; return nil })
	t.Cleanup(func() { SetAvailability(nil, nil) })
	svc.SetSettingsProvider(func() availability.Settings {
		return availability.Settings{
			Show: true, Style: availability.StyleIconText, CurrentPage: true,
			Click: availability.ClickCard, Label: "В библиотеке", Blacklist: "blocked.example",
		}.Normalized()
	})

	var state struct {
		Version  int64                 `json:"version"`
		Settings availability.Settings `json:"settings"`
	}
	if err := json.Unmarshal([]byte(AvailabilityStateJSON()), &state); err != nil {
		t.Fatalf("state: %v", err)
	}
	if state.Version != 1 || state.Settings.Label != "В библиотеке" {
		t.Fatalf("state = %+v", state)
	}
	var works availability.Works
	if err := json.Unmarshal([]byte(AvailabilityWorksJSON()), &works); err != nil {
		t.Fatalf("works: %v", err)
	}
	if works.URLs["site.example/g/1"] != "local:a.zip" {
		t.Fatalf("works = %+v", works)
	}

	// совпадение URL: плашка и бейдж показываются
	var st PageStatus
	if err := json.Unmarshal([]byte(AvailabilityPageJSON("https://site.example/g/1/?utm_source=x")), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Visible || !st.Show || st.Key != "local:a.zip" || st.Click != availability.ClickCard || st.Label != "В библиотеке" || st.Style != availability.StyleIconText {
		t.Fatalf("page status = %+v", st)
	}
	svc.SetSettingsProvider(func() availability.Settings {
		return availability.Settings{Show: true, CurrentPage: true, Style: availability.StyleIcon, Label: "В библиотеке"}.Normalized()
	})
	if err := json.Unmarshal([]byte(AvailabilityPageJSON("https://site.example/g/1/")), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Visible || !st.Show || st.Style != availability.StyleIcon {
		t.Fatalf("page status style=icon: %+v", st)
	}
	// нет совпадения: обозначение включено (контурная иконка видна), плашки нет
	if err := json.Unmarshal([]byte(AvailabilityPageJSON("https://site.example/g/2/")), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Visible || st.Show || st.Key != "" {
		t.Fatalf("несовпавшая страница: %+v", st)
	}
	// страница вне http(s): обозначение неактивно
	if err := json.Unmarshal([]byte(AvailabilityPageJSON("about:blank")), &st); err != nil {
		t.Fatal(err)
	}
	if st.Visible || st.Show {
		t.Fatalf("about:blank: %+v", st)
	}
	// плашка выключена настройкой: иконка и плашка скрыты
	svc.SetSettingsProvider(func() availability.Settings {
		return availability.Settings{Show: true, CurrentPage: false, Label: "In library"}.Normalized()
	})
	if err := json.Unmarshal([]byte(AvailabilityPageJSON("https://site.example/g/1/")), &st); err != nil {
		t.Fatal(err)
	}
	if st.Visible || st.Show {
		t.Fatalf("current_page=false: %+v", st)
	}
	// показ обозначений выключен: иконка и плашка скрыты
	svc.SetSettingsProvider(func() availability.Settings {
		return availability.Settings{Show: false, CurrentPage: true, Label: "In library"}.Normalized()
	})
	if err := json.Unmarshal([]byte(AvailabilityPageJSON("https://site.example/g/1/")), &st); err != nil {
		t.Fatal(err)
	}
	if st.Visible || st.Show {
		t.Fatalf("show=false: %+v", st)
	}
	// сайт в чёрном списке: иконка и плашка скрыты
	svc.SetSettingsProvider(func() availability.Settings {
		return availability.Settings{Show: true, CurrentPage: true, Blacklist: "site.example"}.Normalized()
	})
	if err := json.Unmarshal([]byte(AvailabilityPageJSON("https://site.example/g/1/")), &st); err != nil {
		t.Fatal(err)
	}
	if st.Visible || st.Show {
		t.Fatalf("чёрный список: %+v", st)
	}

	// открытие произведения и отказ для неизвестного ключа
	if err := AvailabilityOpen("local:a.zip"); err != nil || opened != "local:a.zip" {
		t.Fatalf("open: %v %q", err, opened)
	}
	opened = ""
	if err := AvailabilityOpen("local:none.zip"); err == nil || opened != "" {
		t.Fatalf("неизвестный ключ открыт: %v %q", err, opened)
	}
	SetAvailability(nil, nil)
	if AvailabilityStateJSON() != "" || AvailabilityPageJSON("https://site.example/g/1/") != "" {
		t.Fatal("без сервиса должны быть пустые ответы")
	}
	if err := AvailabilityOpen("local:a.zip"); err == nil {
		t.Fatal("без сервиса открытие должно отклоняться")
	}
}
