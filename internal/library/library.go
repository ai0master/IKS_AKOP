// Package library — бібліотека інституційних документів ЗВО (статут, положення, правила прийому тощо).
// Документ додається один раз і підключається як доказ до багатьох полів; нова версія документа
// не затирає попередні, а підключені докази можна оновити одним кліком.
package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"akop/internal/project"
)

// Doc — документ бібліотеки.
type Doc struct {
	ID         string              `json:"id"`
	Title      string              `json:"title"`
	Kind       string              `json:"kind"` // FILE або URL
	File       string              `json:"file,omitempty"`
	URL        string              `json:"url,omitempty"`
	SHA256     string              `json:"sha256,omitempty"`
	Category   string              `json:"category,omitempty"`
	Note       string              `json:"note,omitempty"`
	ApprovedAt string              `json:"approvedAt,omitempty"`
	ValidUntil string              `json:"validUntil,omitempty"`
	Version    int                 `json:"version"`
	Versions   []project.EvVersion `json:"versions,omitempty"`
	AddedBy    string              `json:"addedBy,omitempty"`
	AddedAt    string              `json:"addedAt"`
	UpdatedAt  string              `json:"updatedAt"`
	CheckCode  int                 `json:"checkCode,omitempty"`
	CheckAt    string              `json:"checkAt,omitempty"`
	CheckError string              `json:"checkError,omitempty"`
}

// ErrNotFound — документа немає.
var ErrNotFound = errors.New("документ бібліотеки не знайдено")

// Store — індекс бібліотеки у файлі library.json.
type Store struct {
	mu   sync.Mutex
	path string
	docs []Doc
}

// Open читає індекс (відсутній файл — порожня бібліотека).
func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "library.json")}
	b, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return s, err
	}
	if err := json.Unmarshal(b, &s.docs); err != nil {
		return s, fmt.Errorf("library.json: %w", err)
	}
	return s, nil
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.docs, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// List повертає документи (за категорією, потім за назвою).
func (s *Store) List() []Doc {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Doc(nil), s.docs...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return out
}

// Get повертає документ за id.
func (s *Store) Get(id string) (Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.docs {
		if d.ID == id {
			return d, nil
		}
	}
	return Doc{}, ErrNotFound
}

func check(d *Doc) error {
	d.Title = strings.Join(strings.Fields(d.Title), " ")
	d.Category = strings.Join(strings.Fields(d.Category), " ")
	d.Note = strings.TrimSpace(d.Note)
	if d.Title == "" {
		return fmt.Errorf("%w: вкажіть назву документа", project.ErrInvalid)
	}
	if len([]rune(d.Title)) > 300 || len([]rune(d.Category)) > 80 || len([]rune(d.Note)) > 1000 {
		return fmt.Errorf("%w: надто довгі назва, категорія чи примітка", project.ErrInvalid)
	}
	for _, v := range []struct{ n, s string }{{"дата затвердження", d.ApprovedAt}, {"чинний до", d.ValidUntil}} {
		if v.s == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", v.s); err != nil {
			return fmt.Errorf("%w: %s має вигляд РРРР-ММ-ДД", project.ErrInvalid, v.n)
		}
	}
	return nil
}

// Add додає документ.
func (s *Store) Add(d Doc, now time.Time) (Doc, error) {
	if err := check(&d); err != nil {
		return Doc{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d.Version = 1
	d.AddedAt, d.UpdatedAt = now.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339)
	s.docs = append(s.docs, d)
	return d, s.save()
}

// Meta — метадані, які можна змінити без нової версії файлу.
type Meta struct {
	Title, Category, Note, ApprovedAt, ValidUntil, URL string
}

// UpdateMeta змінює метадані. Для URL-документа зміна адреси — це нова версія.
func (s *Store) UpdateMeta(id string, m Meta, now time.Time) (Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.docs {
		if s.docs[i].ID != id {
			continue
		}
		d := s.docs[i]
		d.Title, d.Category, d.Note, d.ApprovedAt, d.ValidUntil = m.Title, m.Category, m.Note, m.ApprovedAt, m.ValidUntil
		if err := check(&d); err != nil {
			return Doc{}, err
		}
		if d.Kind == "URL" && m.URL != "" && m.URL != d.URL {
			d.Versions = append(d.Versions, project.EvVersion{N: d.Version, File: d.URL, At: d.UpdatedAt})
			d.Version++
			d.URL = m.URL
			d.CheckCode, d.CheckAt, d.CheckError = 0, "", ""
		}
		d.UpdatedAt = now.UTC().Format(time.RFC3339)
		s.docs[i] = d
		return d, s.save()
	}
	return Doc{}, ErrNotFound
}

// NewVersion замінює файл документа новою версією.
func (s *Store) NewVersion(id, rel, sha, by string, now time.Time) (Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.docs {
		d := &s.docs[i]
		if d.ID != id {
			continue
		}
		if d.Kind != "FILE" {
			return Doc{}, fmt.Errorf("%w: у документа-посилання змініть адресу", project.ErrInvalid)
		}
		if d.SHA256 == sha {
			return Doc{}, fmt.Errorf("%w: це той самий файл, що вже в бібліотеці", project.ErrInvalid)
		}
		d.Versions = append(d.Versions, project.EvVersion{N: d.Version, File: d.File, SHA256: d.SHA256, At: d.UpdatedAt, By: by})
		d.Version++
		d.File, d.SHA256 = rel, sha
		d.UpdatedAt = now.UTC().Format(time.RFC3339)
		return *d, s.save()
	}
	return Doc{}, ErrNotFound
}

// SetCheck зберігає результат перевірки посилання.
func (s *Store) SetCheck(id string, code int, errText string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.docs {
		if s.docs[i].ID == id {
			s.docs[i].CheckCode, s.docs[i].CheckError, s.docs[i].CheckAt = code, errText, now.UTC().Format(time.RFC3339)
			_ = s.save()
			return
		}
	}
}

// Delete прибирає документ з бібліотеки (підключені докази лишаються у справах).
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.docs {
		if s.docs[i].ID == id {
			s.docs = append(s.docs[:i], s.docs[i+1:]...)
			return s.save()
		}
	}
	return ErrNotFound
}
