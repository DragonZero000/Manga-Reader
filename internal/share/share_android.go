//go:build android

// Package share — системная передача файлов, изображений и текста наружу.
package share

/*
#include <stdint.h>
#include <stdlib.h>
char *shShareFiles(uintptr_t env, uintptr_t ctx, const char **paths, int n, const char *mime);
char *shShareText(uintptr_t env, uintptr_t ctx, const char *subject, const char *text);
*/
import "C"

import (
	"errors"
	"image"
	"image/png"
	"os"
	"unsafe"

	"fyne.io/fyne/v2/driver"
)

// CanShareFiles сообщает, что платформа умеет передавать файлы.
func CanShareFiles() bool { return true }

// ShareFiles открывает системный выбор приложений с файлами paths и MIME-типом
// mimeType. Файлы должны лежать в кэш-папке приложения (FileProvider).
func ShareFiles(paths []string, mimeType string) error {
	if len(paths) == 0 {
		return errors.New("no files to share")
	}
	cpaths := make([]*C.char, len(paths))
	for i, p := range paths {
		cpaths[i] = C.CString(p)
		defer C.free(unsafe.Pointer(cpaths[i]))
	}
	cm := C.CString(mimeType)
	defer C.free(unsafe.Pointer(cm))
	return native(func(env, ctx C.uintptr_t) *C.char {
		return C.shShareFiles(env, ctx, (**C.char)(unsafe.Pointer(&cpaths[0])), C.int(len(cpaths)), cm)
	})
}

// ShareImage кодирует изображение в PNG во временный файл кэш-папки и отдаёт
// его в системный выбор приложений; файл живёт до следующего запуска
// приложения (получатель читает его после выбора; cleanupShareTemp при
// старте).
func ShareImage(img image.Image) error {
	if img == nil {
		return errors.New("no image to share")
	}
	if img.Bounds().Empty() {
		return errors.New("empty image")
	}
	f, err := os.CreateTemp("", "mangareader-share-*.png")
	if err != nil {
		return err
	}
	name := f.Name()
	werr := png.Encode(f, img)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(name)
		return werr
	}
	// файл остаётся до следующего запуска: получатель читает его после
	// выбора приложения, выборщик не сообщает момент передачи
	return ShareFiles([]string{name}, "image/png")
}

// ShareText открывает системный выбор приложений с текстом (как DevReport.share).
func ShareText(subject, text string) error {
	cs, cx := C.CString(subject), C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(cx))
	return native(func(env, ctx C.uintptr_t) *C.char {
		return C.shShareText(env, ctx, cs, cx)
	})
}

func native(call func(env, ctx C.uintptr_t) *C.char) error {
	return driver.RunNative(func(c any) error {
		ac, ok := c.(*driver.AndroidContext)
		if !ok {
			return errors.New("no Android context")
		}
		if e := call(C.uintptr_t(ac.Env), C.uintptr_t(ac.Ctx)); e != nil {
			defer C.free(unsafe.Pointer(e))
			return errors.New(C.GoString(e))
		}
		return nil
	})
}
