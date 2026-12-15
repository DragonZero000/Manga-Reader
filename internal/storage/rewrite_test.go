package storage

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestFSRewriteReplacesContent(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sub/a.zip", "old content")
	st := NewFS(root)
	err := st.Rewrite("sub/a.zip", func(w io.Writer) error {
		_, err := w.Write([]byte("new content"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "sub", "a.zip"))
	if err != nil || string(data) != "new content" {
		t.Fatalf("содержимое: %q %v", data, err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "sub"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "a.zip" {
		t.Fatalf("временные файлы остались: %v %v", entries, err)
	}
}

func TestFSRewriteFailureKeepsOriginal(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.zip", "original")
	st := NewFS(root)
	boom := errors.New("boom")
	err := st.Rewrite("a.zip", func(w io.Writer) error {
		w.Write([]byte("partial"))
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("ошибка записи: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "a.zip"))
	if string(data) != "original" {
		t.Fatalf("оригинал изменён: %q", data)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Fatalf("временный файл не удалён: %v", entries)
	}

	// нет места — типизированная ошибка
	err = st.Rewrite("a.zip", func(w io.Writer) error { return syscall.ENOSPC })
	if !errors.Is(err, ErrNoSpace) {
		t.Fatalf("ENOSPC: %v", err)
	}
}

func TestFSRewriteMissingTarget(t *testing.T) {
	st := NewFS(t.TempDir())
	err := st.Rewrite("missing.zip", func(w io.Writer) error { return nil })
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("отсутствующий файл: %v", err)
	}
}

func TestWriterOf(t *testing.T) {
	if w, ok := WriterOf(wrapped{NewFS(t.TempDir())}); !ok || w == nil {
		t.Fatal("запись в обёртке не найдена")
	}
	if _, ok := WriterOf(plain{}); ok {
		t.Fatal("хранилище без записи")
	}
	if _, ok := WriterOf(nil); ok {
		t.Fatal("nil")
	}
}
