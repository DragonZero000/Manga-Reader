//go:build android

package storage

/*
#cgo LDFLAGS: -landroid -llog
#include <stdint.h>
#include <stdlib.h>
int safTakePersistable(uintptr_t env, uintptr_t ctx, const char *uri, char **err);
int safIsPersisted(uintptr_t env, uintptr_t ctx, const char *uri, int write);
char *safTreeDocId(uintptr_t env, const char *uri, char **err);
char *safListChildren(uintptr_t env, uintptr_t ctx, const char *tree, const char *docId, char **err);
int safOpenFd(uintptr_t env, uintptr_t ctx, const char *tree, const char *docId, char **err);
int safDeleteDocument(uintptr_t env, uintptr_t ctx, const char *tree, const char *docId, char **err);
char *safCreateDocument(uintptr_t env, uintptr_t ctx, const char *tree, const char *parentId, const char *mime, const char *name, char **err);
int safOpenWriteFd(uintptr_t env, uintptr_t ctx, const char *tree, const char *docId, char **err);
char *safRenameDocument(uintptr_t env, uintptr_t ctx, const char *tree, const char *docId, const char *name, char **err);
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"fyne.io/fyne/v2/driver"
)

// Удаление на Android: хранилище SAF, всегда безвозвратно (корзины нет).
const (
	CanDelete = true
	HasTrash  = false
)

// dirMime — MIME-тип папки в DocumentsContract.
const dirMime = "vnd.android.document/directory"

// SAF — папка, выбранная пользователем через Storage Access Framework.
// Файлы открываются через дескриптор, выданный системой (без копирования).
type SAF struct {
	tree string // content://…/tree/…

	mu    sync.RWMutex
	files map[string]safFile // по относительному пути — из последнего обхода
}

type safFile struct {
	docID string
	size  int64
}

// NewSAF создаёт хранилище для дерева tree.
func NewSAF(tree string) *SAF { return &SAF{tree: tree, files: map[string]safFile{}} }

// TakePersistable делает разрешение на чтение и запись дерева постоянным.
// Вызывать сразу после выбора папки, пока действует временный доступ.
func TakePersistable(tree string) error {
	return jni(func(env, ctx C.uintptr_t) error {
		cu := C.CString(tree)
		defer C.free(unsafe.Pointer(cu))
		var e *C.char
		C.safTakePersistable(env, ctx, cu, &e)
		return cerr(e)
	})
}

// Name — папка для показа: «Download/manga» для «primary:Download/manga».
func (s *SAF) Name() string {
	id, err := treeDocID(s.tree)
	if err != nil || id == "" {
		return s.tree
	}
	vol, p, ok := strings.Cut(id, ":")
	if !ok {
		return id
	}
	if vol == "primary" {
		return p
	}
	return p + " (" + vol + ")"
}

// Walk обходит дерево. Отозванное разрешение и недоступная папка — ошибка
// ErrUnavailable, а не пустой список: на неуспешном обходе сверка
// пользовательских данных ничего не помечает сиротами. Если провайдер всё же
// вернёт пустой список, защищает правило пустой папки (новых сирот нет).
// Недоступная подпапка пропускается: её записи станут сиротами и вернутся
// при следующем успешном обходе (удаляются только по истечении срока).
func (s *SAF) Walk(ctx context.Context, fn func(Entry) error) error {
	if !isPersisted(s.tree) {
		return fmt.Errorf("%w: no permission for the folder", ErrUnavailable)
	}
	root, err := treeDocID(s.tree)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	files := map[string]safFile{}
	var walk func(docID, rel string, top bool) error
	walk = func(docID, rel string, top bool) error {
		children, err := listChildren(s.tree, docID)
		if err != nil {
			if top {
				return fmt.Errorf("%w: %v", ErrUnavailable, err)
			}
			return nil // недоступная подпапка — пропускаем
		}
		for _, c := range children {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			p := c.name
			if rel != "" {
				p = rel + "/" + c.name
			}
			isDir := c.mime == dirMime
			if !isDir {
				// соответствие нужно уже в fn: сканер открывает архив сразу
				f := safFile{docID: c.id, size: c.size}
				files[p] = f
				s.mu.Lock()
				s.files[p] = f
				s.mu.Unlock()
			}
			if err := fn(Entry{RelPath: p, Size: c.size, ModTime: time.UnixMilli(c.mod), IsDir: isDir}); err != nil {
				return err
			}
			if isDir {
				if err := walk(c.id, p, false); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, "", true); err != nil {
		return err
	}
	// заменить целиком — удалённые файлы исчезают
	s.mu.Lock()
	s.files = files
	s.mu.Unlock()
	return nil
}

func (s *SAF) Open(relPath string) (File, error) {
	s.mu.RLock()
	f, ok := s.files[relPath]
	s.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("file %q not found in the folder: %w", relPath, os.ErrNotExist)
	}
	var file *os.File
	err := jni(func(env, ctx C.uintptr_t) error {
		ct, cd := C.CString(s.tree), C.CString(f.docID)
		defer C.free(unsafe.Pointer(ct))
		defer C.free(unsafe.Pointer(cd))
		var e *C.char
		fd := C.safOpenFd(env, ctx, ct, cd, &e)
		if err := cerr(e); err != nil {
			return err
		}
		file = os.NewFile(uintptr(fd), relPath)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return NewOSFile(file, f.size), nil
}

// CanTrash: у папки SAF корзины нет — удаление всегда безвозвратное.
func (s *SAF) CanTrash(relPath string) (bool, error) {
	_, err := cleanRel(relPath)
	return false, err
}

// Delete удаляет документ relPath из выбранной папки (всегда безвозвратно,
// permanent не учитывается). Без постоянного доступа на запись — ErrNoWriteAccess
// без попытки удаления.
func (s *SAF) Delete(relPath string, _ bool) error {
	rel, err := cleanRel(relPath)
	if err != nil {
		return err
	}
	if !HasWriteAccess(s.tree) {
		return ErrNoWriteAccess
	}
	docID, err := s.docID(rel)
	if err != nil {
		return err
	}
	err = jni(func(env, ctx C.uintptr_t) error {
		ct, cd := C.CString(s.tree), C.CString(docID)
		defer C.free(unsafe.Pointer(ct))
		defer C.free(unsafe.Pointer(cd))
		var e *C.char
		C.safDeleteDocument(env, ctx, ct, cd, &e)
		return cerr(e)
	})
	if err != nil {
		return fmt.Errorf("deleting %q: %w", rel, err)
	}
	s.mu.Lock()
	delete(s.files, rel)
	s.mu.Unlock()
	return nil
}

// Rewrite SAF: новый документ во временном имени, запись, удаление старого
// документа, переименование нового в исходное имя. Оригинал цел до конца
// записи нового документа; если запись не удалась, новый документ удаляется.
func (s *SAF) Rewrite(relPath string, write func(w io.Writer) error) error {
	rel, err := cleanRel(relPath)
	if err != nil {
		return err
	}
	if !HasWriteAccess(s.tree) {
		return ErrNoWriteAccess
	}
	oldID, err := s.docID(rel)
	if err != nil {
		return err
	}
	parentRel, base := path.Split(rel)
	parentRel = strings.TrimSuffix(parentRel, "/")
	var parentID string
	if parentRel == "" {
		parentID, err = treeDocID(s.tree)
	} else {
		parentID, err = s.docID(parentRel)
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	mimeType := mime.TypeByExtension(path.Ext(base))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	tmpName := fmt.Sprintf(".rewrite-%d.tmp", time.Now().UnixNano())
	newID, err := createDoc(s.tree, parentID, mimeType, tmpName)
	if err != nil {
		log.Printf("storage: rewriting %s: creating a temporary document: %v", rel, err)
		return rewriteError(rel, err)
	}
	rollback := func() {
		if err := deleteDoc(s.tree, newID); err != nil {
			log.Printf("storage: rewriting %s: removing the temporary document: %v", rel, err)
		}
	}
	fd, err := openWriteFD(s.tree, newID)
	if err != nil {
		rollback()
		log.Printf("storage: rewriting %s: opening for writing: %v", rel, err)
		return rewriteError(rel, err)
	}
	f := os.NewFile(uintptr(fd), tmpName)
	werr := write(f)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr != nil {
		rollback()
		log.Printf("storage: rewriting %s: %v", rel, werr)
		return rewriteError(rel, werr)
	}
	if err := deleteDoc(s.tree, oldID); err != nil {
		rollback()
		log.Printf("storage: rewriting %s: deleting the old document: %v", rel, err)
		return fmt.Errorf("deleting the old version of %q: %w", rel, err)
	}
	renamedID, err := renameDoc(s.tree, newID, base)
	if err != nil {
		// старый документ уже удалён — новый остаётся под временным именем,
		// чтобы данные не пропали; операция завершается ошибкой
		s.mu.Lock()
		delete(s.files, rel)
		s.mu.Unlock()
		log.Printf("storage: rewriting %s: renaming the new document: %v", rel, err)
		return fmt.Errorf("renaming the rewritten %q: %w", rel, err)
	}
	s.mu.Lock()
	s.files[rel] = safFile{docID: renamedID}
	s.mu.Unlock()
	return nil
}

func createDoc(tree, parentID, mimeType, name string) (string, error) {
	var id string
	err := jni(func(env, ctx C.uintptr_t) error {
		ct, cp := C.CString(tree), C.CString(parentID)
		cm, cn := C.CString(mimeType), C.CString(name)
		defer C.free(unsafe.Pointer(ct))
		defer C.free(unsafe.Pointer(cp))
		defer C.free(unsafe.Pointer(cm))
		defer C.free(unsafe.Pointer(cn))
		var e *C.char
		r := C.safCreateDocument(env, ctx, ct, cp, cm, cn, &e)
		if err := cerr(e); err != nil {
			return err
		}
		defer C.free(unsafe.Pointer(r))
		id = C.GoString(r)
		return nil
	})
	return id, err
}

func openWriteFD(tree, docID string) (int, error) {
	var fd int
	err := jni(func(env, ctx C.uintptr_t) error {
		ct, cd := C.CString(tree), C.CString(docID)
		defer C.free(unsafe.Pointer(ct))
		defer C.free(unsafe.Pointer(cd))
		var e *C.char
		fd = int(C.safOpenWriteFd(env, ctx, ct, cd, &e))
		return cerr(e)
	})
	return fd, err
}

func renameDoc(tree, docID, name string) (string, error) {
	var id string
	err := jni(func(env, ctx C.uintptr_t) error {
		ct, cd, cn := C.CString(tree), C.CString(docID), C.CString(name)
		defer C.free(unsafe.Pointer(ct))
		defer C.free(unsafe.Pointer(cd))
		defer C.free(unsafe.Pointer(cn))
		var e *C.char
		r := C.safRenameDocument(env, ctx, ct, cd, cn, &e)
		if err := cerr(e); err != nil {
			return err
		}
		defer C.free(unsafe.Pointer(r))
		id = C.GoString(r)
		return nil
	})
	return id, err
}

func deleteDoc(tree, docID string) error {
	return jni(func(env, ctx C.uintptr_t) error {
		ct, cd := C.CString(tree), C.CString(docID)
		defer C.free(unsafe.Pointer(ct))
		defer C.free(unsafe.Pointer(cd))
		var e *C.char
		C.safDeleteDocument(env, ctx, ct, cd, &e)
		return cerr(e)
	})
}

// docID — id документа по относительному пути: из последнего обхода, иначе
// поиском по именам от корня дерева.
func (s *SAF) docID(rel string) (string, error) {
	s.mu.RLock()
	f, ok := s.files[rel]
	s.mu.RUnlock()
	if ok {
		return f.docID, nil
	}
	id, err := treeDocID(s.tree)
	if err != nil {
		return "", err
	}
next:
	for _, name := range strings.Split(rel, "/") {
		children, err := listChildren(s.tree, id)
		if err != nil {
			return "", err
		}
		for _, c := range children {
			if c.name == name {
				id = c.id
				continue next
			}
		}
		return "", fmt.Errorf("file %q not found in the folder: %w", rel, os.ErrNotExist)
	}
	return id, nil
}

// --- JNI ---

type child struct {
	id, name, mime string
	size, mod      int64
}

func jni(fn func(env, ctx C.uintptr_t) error) error {
	return driver.RunNative(func(c any) error {
		ac, ok := c.(*driver.AndroidContext)
		if !ok {
			return errors.New("no Android context")
		}
		return fn(C.uintptr_t(ac.Env), C.uintptr_t(ac.Ctx))
	})
}

func cerr(e *C.char) error {
	if e == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(e))
	return errors.New(C.GoString(e))
}

func isPersisted(uri string) bool { return persisted(uri, false) }

// HasWriteAccess — у приложения есть постоянный доступ на запись к дереву
// (папки, выбранные до появления браузера, открыты только на чтение).
func HasWriteAccess(tree string) bool { return persisted(tree, true) }

func persisted(uri string, write bool) (ok bool) {
	w := C.int(0)
	if write {
		w = 1
	}
	jni(func(env, ctx C.uintptr_t) error {
		cu := C.CString(uri)
		defer C.free(unsafe.Pointer(cu))
		ok = C.safIsPersisted(env, ctx, cu, w) == 1
		return nil
	})
	return ok
}

func treeDocID(uri string) (id string, err error) {
	err = jni(func(env, _ C.uintptr_t) error {
		cu := C.CString(uri)
		defer C.free(unsafe.Pointer(cu))
		var e *C.char
		r := C.safTreeDocId(env, cu, &e)
		if err := cerr(e); err != nil {
			return err
		}
		defer C.free(unsafe.Pointer(r))
		id = C.GoString(r)
		return nil
	})
	return id, err
}

func listChildren(tree, docID string) (out []child, err error) {
	err = jni(func(env, ctx C.uintptr_t) error {
		ct, cd := C.CString(tree), C.CString(docID)
		defer C.free(unsafe.Pointer(ct))
		defer C.free(unsafe.Pointer(cd))
		var e *C.char
		r := C.safListChildren(env, ctx, ct, cd, &e)
		if err := cerr(e); err != nil {
			return err
		}
		defer C.free(unsafe.Pointer(r))
		for _, rec := range strings.Split(C.GoString(r), "\x1e") {
			f := strings.Split(rec, "\x1f")
			if len(f) != 5 {
				continue
			}
			size, _ := strconv.ParseInt(f[3], 10, 64)
			mod, _ := strconv.ParseInt(f[4], 10, 64)
			out = append(out, child{id: f[0], name: f[1], mime: f[2], size: size, mod: mod})
		}
		return nil
	})
	return out, err
}
