//go:build windows

// Package share — системная передача файлов, изображений и текста наружу.
// Windows: файлы — CF_HDROP в буфер обмена, изображения — CF_DIB, текст —
// CF_UNICODETEXT; Android: системный выбор приложений (FileProvider +
// ACTION_SEND через JNI); прочие платформы — ErrUnsupported.
package share

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/image/bmp"
	"golang.org/x/sys/windows"
)

// CanShareFiles сообщает, что платформа умеет передавать файлы.
func CanShareFiles() bool { return true }

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procSetClipboardData = user32.NewProc("SetClipboardData")

	procGlobalAlloc   = kernel32.NewProc("GlobalAlloc")
	procGlobalLock    = kernel32.NewProc("GlobalLock")
	procGlobalUnlock  = kernel32.NewProc("GlobalUnlock")
	procGlobalFree    = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")
)

// Форматы буфера обмена и флаги памяти.
const (
	cfDIB         = 8
	cfUnicodeText = 13
	cfHDrop       = 15
	gmemMoveable  = 0x0002
)

// ShareFiles копирует пути файлов в буфер обмена (CF_HDROP): файл вставляется
// в другие программы и папки без копирования. mimeType не используется.
func ShareFiles(paths []string, _ string) error {
	data, err := hdropData(paths)
	if err != nil {
		return err
	}
	return setClipboard(cfHDrop, data)
}

// ShareImage копирует изображение в буфер обмена (CF_DIB) без масштабирования.
func ShareImage(img image.Image) error {
	data, err := dibFromImage(img)
	if err != nil {
		return err
	}
	return setClipboard(cfDIB, data)
}

// ShareText копирует текст в буфер обмена (CF_UNICODETEXT); subject не
// используется (буфер обмена хранит только текст).
func ShareText(_, text string) error {
	data, err := unicodeTextData(text)
	if err != nil {
		return err
	}
	return setClipboard(cfUnicodeText, data)
}

// hdropData формирует DROPFILES для CF_HDROP: заголовок 20 байт (pFiles=20,
// fWide=TRUE) и список UTF-16LE путей, оканчивающийся двойным нулём.
func hdropData(paths []string) ([]byte, error) {
	if len(paths) == 0 {
		return nil, errors.New("no files to share")
	}
	var units []uint16
	for _, p := range paths {
		if p == "" {
			return nil, errors.New("empty file path")
		}
		u, err := windows.UTF16FromString(p)
		if err != nil {
			return nil, err
		}
		units = append(units, u...)
	}
	units = append(units, 0)
	buf := make([]byte, 20+2*len(units))
	binary.LittleEndian.PutUint32(buf[0:4], 20)
	binary.LittleEndian.PutUint32(buf[16:20], 1)
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[20+2*i:], u)
	}
	return buf, nil
}

// unicodeTextData кодирует текст в UTF-16LE с завершающим нулём.
func unicodeTextData(text string) ([]byte, error) {
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(buf[2*i:], c)
	}
	return buf, nil
}

// dibFromImage кодирует изображение в BMP и отрезает 14-байтный
// BITMAPFILEHEADER: CF_DIB содержит BITMAPINFOHEADER с пикселями.
func dibFromImage(img image.Image) ([]byte, error) {
	if img == nil {
		return nil, errors.New("no image to share")
	}
	if img.Bounds().Empty() {
		return nil, errors.New("empty image")
	}
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, img); err != nil {
		return nil, err
	}
	data := buf.Bytes()
	if len(data) <= 14 {
		return nil, errors.New("invalid BMP data")
	}
	return append([]byte(nil), data[14:]...), nil
}

// setClipboard открывает буфер обмена (с повторами, если его держит другая
// программа), очищает и кладёт данные формата format.
func setClipboard(format uintptr, data []byte) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var ok uintptr
	for i := 0; i < 10; i++ {
		ok, _, _ = procOpenClipboard.Call(0)
		if ok != 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ok == 0 {
		return errors.New("could not open the clipboard")
	}
	defer procCloseClipboard.Call()
	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return errors.New("could not empty the clipboard")
	}

	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return errors.New("could not allocate clipboard memory")
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return errors.New("could not lock clipboard memory")
	}
	if len(data) > 0 {
		procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	}
	runtime.KeepAlive(data)
	procGlobalUnlock.Call(h)

	r, _, _ := procSetClipboardData.Call(format, h)
	if r == 0 {
		procGlobalFree.Call(h)
		return errors.New("could not put data into the clipboard")
	}
	return nil
}
