// Package chat зберігає розмови гаранта з моделлю по полях форми.
// Розмови лежать окремо від проєкту (папка chats/ у даних) і НІКОЛИ не потрапляють у файл .akop.
package chat

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// MaxPerField — скільки повідомлень пам'ятаємо по одному полю; старіші відкидаються.
const MaxPerField = 100

// Msg — одне повідомлення. Via і Sources — службові відомості про відповідь (де оброблено, які уривки використано).
type Msg struct {
	Role    string          `json:"role"` // user | assistant
	Content string          `json:"content"`
	At      string          `json:"at"`
	Via     json.RawMessage `json:"via,omitempty"`
	Sources json.RawMessage `json:"sources,omitempty"`
}

// Store — файлове сховище розмов: один JSON на проєкт.
type Store struct {
	mu  sync.Mutex
	dir string
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}$`)

// Open відкриває (створює) сховище в dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) file(projectID string) (string, error) {
	if !idRe.MatchString(projectID) {
		return "", errors.New("chat: некоректний ідентифікатор проєкту")
	}
	return filepath.Join(s.dir, projectID+".json"), nil
}

func (s *Store) load(projectID string) (map[string][]Msg, string, error) {
	f, err := s.file(projectID)
	if err != nil {
		return nil, "", err
	}
	m := map[string][]Msg{}
	b, err := os.ReadFile(f)
	if errors.Is(err, os.ErrNotExist) {
		return m, f, nil
	}
	if err != nil {
		return nil, f, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return map[string][]Msg{}, f, nil // пошкоджений файл розмов — не причина ламати роботу
	}
	return m, f, nil
}

func (s *Store) save(f string, m map[string][]Msg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f)
}

// Get повертає розмову по полю (порожню, якщо її немає).
func (s *Store) Get(projectID, code string) ([]Msg, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, _, err := s.load(projectID)
	if err != nil {
		return nil, err
	}
	out := m[code]
	if out == nil {
		out = []Msg{}
	}
	return out, nil
}

// Append дописує повідомлення й обрізає розмову до MaxPerField.
func (s *Store) Append(projectID, code string, msgs ...Msg) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, f, err := s.load(projectID)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for i := range msgs {
		if msgs[i].At == "" {
			msgs[i].At = now
		}
	}
	all := append(m[code], msgs...)
	if len(all) > MaxPerField {
		all = all[len(all)-MaxPerField:]
	}
	m[code] = all
	return s.save(f, m)
}

// Clear стирає розмову по полю.
func (s *Store) Clear(projectID, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, f, err := s.load(projectID)
	if err != nil {
		return err
	}
	delete(m, code)
	return s.save(f, m)
}
