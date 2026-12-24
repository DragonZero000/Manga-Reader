package browser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"mangareader/internal/availability"
	"mangareader/internal/model"
)

type bridgeRec struct {
	mu        sync.Mutex
	downloads []string
	shows     int
}

func startBridge(t *testing.T, dir string) (*Bridge, *bridgeRec) {
	t.Helper()
	rec := &bridgeRec{}
	b, err := NewBridge(dir,
		func(rel string) { rec.mu.Lock(); rec.downloads = append(rec.downloads, rel); rec.mu.Unlock() },
		func() { rec.mu.Lock(); rec.shows++; rec.mu.Unlock() })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b, rec
}

func call(t *testing.T, b *Bridge, path, token string, body any) int {
	t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d%s", b.Port(), path), bytes.NewReader(data))
	req.Header.Set("X-MangaReader-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestBridgeAuth(t *testing.T) {
	b, rec := startBridge(t, t.TempDir())
	if len(b.Token()) != 64 {
		t.Fatalf("токен: %q", b.Token())
	}
	if code := call(t, b, "/show", "", nil); code != http.StatusForbidden {
		t.Errorf("без токена: %d", code)
	}
	if code := call(t, b, "/show", "неверный", nil); code != http.StatusForbidden {
		t.Errorf("неверный токен: %d", code)
	}
	if code := call(t, b, "/show", b.Token(), struct{}{}); code != http.StatusNoContent || rec.shows != 1 {
		t.Errorf("show: %d, вызовов %d", code, rec.shows)
	}
}

func TestBridgeDownload(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("адрес страницы хранится в потоке NTFS")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "sub", "g-535147.zip")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("x"), 0o644)
	b, rec := startBridge(t, dir)

	page := "https://site.example/g/535147/"
	if code := call(t, b, "/download", b.Token(), map[string]string{"file": file, "page": page}); code != http.StatusNoContent {
		t.Fatalf("download: %d", code)
	}
	if len(rec.downloads) != 1 || rec.downloads[0] != "sub/g-535147.zip" {
		t.Fatalf("OnDownload: %v", rec.downloads)
	}
	data, err := os.ReadFile(file + ":mangareader.source")
	if err != nil || string(data) != page+"\n" {
		t.Fatalf("поток: %q %v", data, err)
	}

	// вне папки загрузок, не http(s), мусор — отказ без записи
	outside := filepath.Join(t.TempDir(), "x.zip")
	os.WriteFile(outside, []byte("x"), 0o644)
	for _, body := range []map[string]string{
		{"file": outside, "page": page},
		{"file": filepath.Join(dir, "..", "x.zip"), "page": page},
		{"file": "sub/g-535147.zip", "page": page},
		{"file": file, "page": "javascript:alert(1)"},
	} {
		if code := call(t, b, "/download", b.Token(), body); code != http.StatusBadRequest {
			t.Errorf("%v: %d", body, code)
		}
	}
	if _, err := os.Stat(outside + ":mangareader.source"); err == nil {
		t.Error("поток записан вне папки загрузок")
	}
	if len(rec.downloads) != 1 {
		t.Errorf("лишние OnDownload: %v", rec.downloads)
	}
}

func TestInsideDir(t *testing.T) {
	dir := filepath.Join(os.TempDir(), "manga")
	for file, want := range map[string]string{
		filepath.Join(dir, "a.zip"):       "a.zip",
		filepath.Join(dir, "s", "b.zip"):  "s/b.zip",
		filepath.Join(dir, "..", "c.zip"): "",
		dir:                               "",
		filepath.Join(dir+"2", "d.zip"):   "",
		"a.zip":                           "",
	} {
		got, ok := insideDir(dir, file)
		if (want == "") == ok || got != want {
			t.Errorf("%s: %q %v, ожидалось %q", file, got, ok, want)
		}
	}
}

// GET с токеном (или без) и разбор JSON-ответа.
func getJSON(t *testing.T, b *Bridge, path, token string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d%s", b.Port(), path), nil)
	if token != "" {
		req.Header.Set("X-MangaReader-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func TestBridgeAvailability(t *testing.T) {
	avail := availability.NewService()
	avail.Update([]model.Gallery{
		{Key: model.LocalKey("a.zip"), Title: "Ашенная Корона", AltTitle: "Ash Crown", SourceURL: "https://site.example/g/1/"},
		{Key: model.LocalKey("b.zip"), Title: "Корона", SourceURL: "http://Site.Example/g/2"},
	})
	st := avail.Settings()
	st.Show = true
	avail.SetSettings(st)

	var opened []string
	var mu sync.Mutex
	b, err := NewBridgeWithAvailability(t.TempDir(), nil, nil, avail, func(key string) {
		mu.Lock()
		opened = append(opened, key)
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })

	// без токена / с неверным токеном данные библиотеки не раскрываются
	for _, path := range []string{"/availability/state", "/availability/works"} {
		if code, _ := getJSON(t, b, path, ""); code != http.StatusForbidden {
			t.Errorf("%s без токена: %d", path, code)
		}
		if code, _ := getJSON(t, b, path, "неверный"); code != http.StatusForbidden {
			t.Errorf("%s с неверным токеном: %d", path, code)
		}
	}
	if code := call(t, b, "/availability/open", "", map[string]string{"key": "local:a.zip"}); code != http.StatusForbidden {
		t.Errorf("open без токена: %d", code)
	}

	// состояние: версия и настройки
	code, data := getJSON(t, b, "/availability/state", b.Token())
	if code != http.StatusOK {
		t.Fatalf("state: %d %s", code, data)
	}
	var state struct {
		Version  int64                 `json:"version"`
		Settings availability.Settings `json:"settings"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if state.Version != 1 || !state.Settings.Show || state.Settings.Style != availability.StyleIconText {
		t.Fatalf("state: %s", data)
	}

	// снимок индекса
	code, data = getJSON(t, b, "/availability/works", b.Token())
	if code != http.StatusOK {
		t.Fatalf("works: %d %s", code, data)
	}
	var works availability.Works
	if err := json.Unmarshal(data, &works); err != nil {
		t.Fatal(err)
	}
	if works.URLs["site.example/g/1"] != "local:a.zip" || works.URLs["site.example/g/2"] != "local:b.zip" ||
		works.Titles["ашенная корона"] != "local:a.zip" || works.Titles["ash crown"] != "local:a.zip" ||
		works.Keys["local:a.zip"] != "Ашенная Корона" {
		t.Fatalf("works: %+v", works)
	}

	// актуальность настроек без перезапуска моста
	avail.SetSettingsProvider(func() availability.Settings {
		return availability.Settings{Show: false, Style: availability.StyleIcon, Click: availability.ClickApp, Blacklist: "site.example"}
	})
	code, data = getJSON(t, b, "/availability/state", b.Token())
	if code != http.StatusOK || !json.Valid(data) {
		t.Fatalf("state после смены настроек: %d %s", code, data)
	}
	state = struct {
		Version  int64                 `json:"version"`
		Settings availability.Settings `json:"settings"`
	}{}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if state.Settings.Show || state.Settings.Style != availability.StyleIcon || state.Settings.Click != availability.ClickApp ||
		len(state.Settings.Domains) != 1 || state.Settings.Domains[0] != "site.example" {
		t.Fatalf("настройки не обновились: %s", data)
	}

	// открытие известного произведения
	r, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/availability/open", b.Port()),
		bytes.NewReader([]byte(`{"key":"local:a.zip"}`)))
	r.Header.Set("X-MangaReader-Token", b.Token())
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("open: %d", resp.StatusCode)
	}
	mu.Lock()
	if len(opened) != 1 || opened[0] != "local:a.zip" {
		t.Errorf("открытые ключи: %v", opened)
	}
	mu.Unlock()

	// неизвестный ключ отклоняется без открытия
	if code := call(t, b, "/availability/open", b.Token(), map[string]string{"key": "local:none.zip"}); code != http.StatusNotFound {
		t.Errorf("неизвестный ключ: %d", code)
	}
	mu.Lock()
	if len(opened) != 1 {
		t.Errorf("неизвестный ключ вызвал колбэк: %v", opened)
	}
	mu.Unlock()
	// некорректный запрос
	if code := call(t, b, "/availability/open", b.Token(), map[string]string{"key": ""}); code != http.StatusBadRequest {
		t.Errorf("пустой ключ: %d", code)
	}
	b2, _ := NewBridgeWithAvailability(t.TempDir(), nil, nil, nil, nil)
	t.Cleanup(func() { b2.Close() })
	if code, _ := getJSON(t, b2, "/availability/state", b2.Token()); code != http.StatusServiceUnavailable {
		t.Errorf("без сервиса: %d", code)
	}
}
