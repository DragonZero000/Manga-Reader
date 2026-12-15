//go:build !windows && !android

// Package share — системная передача файлов, изображений и текста наружу.
package share

import (
	"errors"
	"image"
)

// ErrUnsupported — передача не поддерживается на этой платформе.
var ErrUnsupported = errors.New("sharing is not supported on this platform")

// CanShareFiles сообщает, что платформа не умеет передавать файлы.
func CanShareFiles() bool { return false }

// ShareFiles: передача не поддерживается.
func ShareFiles([]string, string) error { return ErrUnsupported }

// ShareImage: передача не поддерживается.
func ShareImage(image.Image) error { return ErrUnsupported }

// ShareText: передача не поддерживается.
func ShareText(string, string) error { return ErrUnsupported }
