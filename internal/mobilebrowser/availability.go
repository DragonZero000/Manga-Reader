package mobilebrowser

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"mangareader/internal/availability"
)

// PageStatus — ответ о текущей открытой странице для нативного тулбара и
// плашки Android: совпадает ли её URL с произведением из библиотеки и какие
// настройки применять при нажатии.
type PageStatus struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Click string `json:"click"`
	Style string `json:"style"`
	// Visible — обозначение текущей страницы включено для этого адреса
	// (показ и плашка/бейдж включены, сайт не в чёрном списке): иконка в
	// панели Android видна всегда, когда Visible, — заполненная при
	// совпадении (Show) и контурная без совпадения.
	Visible bool `json:"visible"`
	// Show — адрес совпал с произведением из библиотеки: плашка и
	// заполненный бейдж показываются.
	Show bool `json:"show"`
}

var (
	availMu   sync.RWMutex
	availSvc  *availability.Service
	availOpen func(key string) error
)

// SetAvailability задаёт сервис наличия и обработчик открытия карточки по
// ключу (вызывается из фонового потока Kotlin-моста).
func SetAvailability(svc *availability.Service, open func(key string) error) {
	availMu.Lock()
	availSvc, availOpen = svc, open
	availMu.Unlock()
}

func currentAvailability() (*availability.Service, func(string) error) {
	availMu.RLock()
	defer availMu.RUnlock()
	return availSvc, availOpen
}

// marshalASCII сериализует v в JSON, экранируя все не-ASCII символы через
// \uXXXX: строки безопасно передаются в Kotlin через JNI NewStringUTF
// (модифицированный UTF-8) и одинаково разбираются JSONObject и JS.
func marshalASCII(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Grow(len(data))
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r < utf8.RuneSelf {
			b.WriteByte(byte(r))
		} else if r <= 0xFFFF {
			fmt.Fprintf(&b, "\\u%04x", r)
		} else {
			r -= 0x10000
			hi := 0xD800 + (r >> 10)
			lo := 0xDC00 + (r & 0x3FF)
			fmt.Fprintf(&b, "\\u%04x\\u%04x", hi, lo)
		}
		data = data[size:]
	}
	return b.String(), nil
}

// AvailabilityStateJSON — состояние (версия индекса и настройки) в JSON для
// content script Android.
func AvailabilityStateJSON() string {
	svc, _ := currentAvailability()
	if svc == nil {
		return ""
	}
	data, err := marshalASCII(svc.State())
	if err != nil {
		return ""
	}
	return data
}

// AvailabilityWorksJSON — компактный снимок индекса в JSON.
func AvailabilityWorksJSON() string {
	svc, _ := currentAvailability()
	if svc == nil {
		return ""
	}
	data, err := marshalASCII(svc.Works())
	if err != nil {
		return ""
	}
	return data
}

// AvailabilityPageJSON — состояние обозначения для открытого адреса rawURL:
// Visible — обозначение включено для страницы (показ и плашка/бейдж включены,
// сайт не в чёрном списке); Show — URL совпал с произведением библиотеки (не
// по названию), тогда показывается плашка и заполненный бейдж. При Visible без
// совпадения иконка в панели остаётся контурной.
func AvailabilityPageJSON(rawURL string) string {
	svc, _ := currentAvailability()
	if svc == nil {
		return ""
	}
	st := svc.Settings()
	status := PageStatus{Label: st.Label, Click: st.Click, Style: st.Style}
	if st.Show && st.CurrentPage && availability.NormalizeURL(rawURL) != "" && !st.BlockedURL(rawURL) {
		status.Visible = true
		if key, ok := svc.LookupURL(rawURL); ok {
			status.Key = key
			status.Show = true
		}
	}
	data, err := marshalASCII(status)
	if err != nil {
		return ""
	}
	return data
}

// AvailabilityOpen открывает карточку произведения по ключу из текущего
// индекса (неизвестный ключ отклоняется).
func AvailabilityOpen(key string) error {
	svc, open := currentAvailability()
	if svc == nil {
		return errors.New("availability is unavailable")
	}
	if _, ok := svc.OpenTarget(key); !ok {
		return fmt.Errorf("work %q is not in the library", key)
	}
	if open == nil {
		return errors.New("open work handler is not set")
	}
	return open(key)
}
