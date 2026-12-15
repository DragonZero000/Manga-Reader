//go:build windows

package share

import (
	"encoding/binary"
	"image"
	"image/color"
	"testing"
	"unicode/utf16"
)

func TestCanShareFiles(t *testing.T) {
	if !CanShareFiles() {
		t.Fatal("CanShareFiles() = false на Windows")
	}
}

func TestHDropData(t *testing.T) {
	data, err := hdropData([]string{`C:\a\one.zip`, `D:\two\file name.cbz`})
	if err != nil {
		t.Fatal(err)
	}
	if got := binary.LittleEndian.Uint32(data[0:4]); got != 20 {
		t.Errorf("pFiles = %d", got)
	}
	if got := binary.LittleEndian.Uint32(data[16:20]); got != 1 {
		t.Errorf("fWide = %d", got)
	}
	units := make([]uint16, 0, (len(data)-20)/2)
	for i := 20; i+1 < len(data); i += 2 {
		units = append(units, binary.LittleEndian.Uint16(data[i:]))
	}
	text := string(utf16.Decode(units))
	want := "C:\\a\\one.zip\x00D:\\two\\file name.cbz\x00\x00"
	if text != want {
		t.Fatalf("список путей: %q, ожидалось %q", text, want)
	}
	if _, err := hdropData(nil); err == nil {
		t.Error("пустой список должен давать ошибку")
	}
	if _, err := hdropData([]string{""}); err == nil {
		t.Error("пустой путь должен давать ошибку")
	}
}

func TestUnicodeTextData(t *testing.T) {
	data, err := unicodeTextData("ссылка https://site.example/g/1/")
	if err != nil {
		t.Fatal(err)
	}
	if len(data)%2 != 0 {
		t.Fatalf("нечётная длина %d", len(data))
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	if units[len(units)-1] != 0 {
		t.Error("нет завершающего нуля")
	}
	if got := string(utf16.Decode(units[:len(units)-1])); got != "ссылка https://site.example/g/1/" {
		t.Errorf("текст %q", got)
	}
}

func TestDIBFromImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 5, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 5; x++ {
			img.Set(x, y, color.NRGBA{uint8(x * 40), uint8(y * 60), 200, 255})
		}
	}
	data, err := dibFromImage(img)
	if err != nil {
		t.Fatal(err)
	}
	// CF_DIB — BITMAPINFOHEADER без BITMAPFILEHEADER (14 байт «BM...»)
	if len(data) < 40 || data[0] == 'B' && data[1] == 'M' {
		t.Fatalf("похоже на BMP с файловым заголовком: % x", data[:min(16, len(data))])
	}
	if size := binary.LittleEndian.Uint32(data[0:4]); size != 40 {
		t.Errorf("размер BITMAPINFOHEADER %d", size)
	}
	if w := int32(binary.LittleEndian.Uint32(data[4:8])); w != 5 {
		t.Errorf("ширина %d", w)
	}
	h := int32(binary.LittleEndian.Uint32(data[8:12]))
	if h != 3 && h != -3 {
		t.Errorf("высота %d", h)
	}
	if _, err := dibFromImage(nil); err == nil {
		t.Error("nil-изображение должно давать ошибку")
	}
	if _, err := dibFromImage(image.NewNRGBA(image.Rect(0, 0, 0, 0))); err == nil {
		t.Error("пустое изображение должно давать ошибку")
	}
}

func TestShareFileErrors(t *testing.T) {
	if err := ShareFiles(nil, "application/zip"); err == nil {
		t.Error("ShareFiles без файлов")
	}
}
