// Package sources зберігає тексти файлів освітньої програми (ОП, навчальний план, силабуси)
// і підбирає з них уривки під конкретне поле форми. Файли лишаються лише на цьому ПК
// і не входять до .akop: це вхідні матеріали, а не відповіді гаранта.
package sources

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Обмеження.
const (
	MaxTextChars = 3_000_000 // символів тексту одного файлу
	MaxDocs      = 50
)

// ErrInvalid — некоректне джерело.
var ErrInvalid = errors.New("некоректне джерело")

// Doc — один завантажений файл (метадані).
type Doc struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // docx, pdf, txt
	Chars   int    `json:"chars"`
	Hash    string `json:"hash"`
	AddedAt string `json:"addedAt"`
}

// Store — сховище джерел у папці dir.
type Store struct {
	mu   sync.Mutex
	dir  string
	docs []Doc
	Now  func() time.Time
}

// Open відкриває (або створює) сховище.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, Now: time.Now}
	b, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err == nil {
		if err := json.Unmarshal(b, &s.docs); err != nil {
			return nil, fmt.Errorf("sources/index.json пошкоджено: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func (s *Store) saveIndex() error {
	b, _ := json.MarshalIndent(s.docs, "", "  ")
	tmp := filepath.Join(s.dir, "index.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, "index.json"))
}

// List повертає метадані всіх файлів.
func (s *Store) List() []Doc {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Doc{}, s.docs...)
}

// Add зберігає витягнутий текст. Той самий текст удруге не додається (повертається наявний запис).
func (s *Store) Add(name, kind, text string) (Doc, bool, error) {
	text = Normalize(text)
	if strings.TrimSpace(text) == "" {
		return Doc{}, false, fmt.Errorf("%w: у файлі не знайдено тексту (можливо, це скан без розпізнавання)", ErrInvalid)
	}
	if utf8.RuneCountInString(text) > MaxTextChars {
		return Doc{}, false, fmt.Errorf("%w: текст файлу завеликий", ErrInvalid)
	}
	h := sha256.Sum256([]byte(text))
	hash := hex.EncodeToString(h[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.docs {
		if d.Hash == hash {
			return d, false, nil
		}
	}
	if len(s.docs) >= MaxDocs {
		return Doc{}, false, fmt.Errorf("%w: забагато файлів (максимум %d)", ErrInvalid, MaxDocs)
	}
	var idb [6]byte
	_, _ = rand.Read(idb[:])
	name = strings.TrimSpace(name)
	if name == "" {
		name = "без назви"
	}
	d := Doc{ID: hex.EncodeToString(idb[:]), Name: name, Kind: kind, Chars: utf8.RuneCountInString(text), Hash: hash, AddedAt: s.Now().UTC().Format(time.RFC3339)}
	if err := os.WriteFile(filepath.Join(s.dir, d.ID+".txt"), []byte(text), 0o600); err != nil {
		return Doc{}, false, err
	}
	s.docs = append(s.docs, d)
	if err := s.saveIndex(); err != nil {
		return Doc{}, false, err
	}
	return d, true, nil
}

// Delete видаляє файл за ідентифікатором.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.docs {
		if d.ID == id {
			_ = os.Remove(filepath.Join(s.dir, d.ID+".txt"))
			s.docs = append(s.docs[:i], s.docs[i+1:]...)
			return s.saveIndex()
		}
	}
	return fmt.Errorf("%w: файл не знайдено", ErrInvalid)
}

// Text повертає текст файлу.
func (s *Store) Text(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.textLocked(id)
}

func (s *Store) textLocked(id string) (string, error) {
	for _, d := range s.docs {
		if d.ID == id {
			b, err := os.ReadFile(filepath.Join(s.dir, d.ID+".txt"))
			return string(b), err
		}
	}
	return "", fmt.Errorf("%w: файл не знайдено", ErrInvalid)
}

// Chunks повертає уривки всіх файлів у порядку додавання.
func (s *Store) Chunks() []Chunk {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []Chunk
	docs := append([]Doc(nil), s.docs...)
	sort.SliceStable(docs, func(i, j int) bool { return docs[i].AddedAt < docs[j].AddedAt })
	for _, d := range docs {
		t, err := s.textLocked(d.ID)
		if err != nil {
			continue
		}
		all = append(all, SplitChunks(d.ID, d.Name, t)...)
	}
	return all
}

// Normalize приводить текст до єдиного вигляду: \n, без керівних символів, без зайвих порожніх рядків.
func Normalize(t string) string {
	t = strings.ReplaceAll(t, "\r\n", "\n")
	t = strings.ReplaceAll(t, "\r", "\n")
	t = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == 0xA0 || r == 0x2007 || r == 0x202F:
			return ' '
		case r < 0x20 || r == 0x7F || r == 0xFFFD:
			return -1
		}
		return r
	}, t)
	lines := strings.Split(t, "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, l := range lines {
		l = strings.TrimSpace(strings.Join(strings.Fields(l), " "))
		if l == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
