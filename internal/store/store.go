// Package store зберігає проєкт на диску (project.xml + evidence/) і дає безпечні зміни.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"akop/internal/akopfile"
	"akop/internal/framework"
	"akop/internal/project"
)

// MaxEvidenceSize — найбільший розмір одного файлу доказу.
const MaxEvidenceSize = 100 << 20

// ErrNoProject — проєкт ще не створено.
var ErrNoProject = errors.New("проєкт не створено")

// Store — сховище одного проєкту.
type Store struct {
	mu      sync.Mutex
	dir     string
	host    string
	FW      *framework.Framework
	p       *project.Project
	pending map[string]*pendingImport
	Now     func() time.Time

	lastAuto time.Time // час останнього автоматичного знімка
	snapSeq  int
	actor    string // хто виконує поточну дію (роль і ім'я) — потрапляє в журнал справи
}

// SetActor задає підпис виконавця дій для журналу справи.
func (s *Store) SetActor(a string) { s.mu.Lock(); s.actor = a; s.mu.Unlock() }

type pendingImport struct {
	in      *akopfile.Imported
	expires time.Time
}

// Open відкриває сховище в папці dir.
func Open(dir, host string, fw *framework.Framework) (*Store, error) {
	for _, d := range []string{dir, filepath.Join(dir, "evidence"), filepath.Join(dir, "backups"), filepath.Join(dir, "evtext")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	s := &Store{dir: dir, host: host, FW: fw, pending: map[string]*pendingImport{}, Now: time.Now}
	b, err := os.ReadFile(filepath.Join(dir, "project.xml"))
	if err == nil {
		var p project.Project
		if err := xml.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("project.xml пошкоджено: %w", err)
		}
		s.p = &p
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// Dir повертає папку даних.
func (s *Store) Dir() string { return s.dir }

// Host — ім'я цього ПК.
func (s *Store) Host() string { return s.host }

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func clone(p *project.Project) (*project.Project, error) {
	b, err := xml.Marshal(p)
	if err != nil {
		return nil, err
	}
	var c project.Project
	if err := xml.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Get повертає копію проєкту.
func (s *Store) Get() (*project.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.p == nil {
		return nil, ErrNoProject
	}
	return clone(s.p)
}

// Has повідомляє, чи є проєкт.
func (s *Store) Has() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.p != nil }

// Create створює новий проєкт; наявний не перезаписується.
func (s *Store) Create(p project.Program) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.p != nil {
		return errors.New("проєкт уже існує: відкрийте файл .akop як новий проєкт, щоб замінити його")
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: потрібна назва ОП", project.ErrInvalid)
	}
	switch p.Level {
	case "B", "M", "PhD":
	default:
		return fmt.Errorf("%w: рівень має бути B, M або PhD", project.ErrInvalid)
	}
	np := project.New(newID(), p, s.FW, s.Now())
	return s.commit(np)
}

// Update виконує зміну над копією й зберігає її при успіху.
func (s *Store) Update(fn func(p *project.Project, now time.Time) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.p == nil {
		return ErrNoProject
	}
	c, err := clone(s.p)
	if err != nil {
		return err
	}
	s.autoSnapshotLocked()
	c.Actor = s.actor
	if err := fn(c, s.Now()); err != nil {
		return err
	}
	c.Case.PruneRefs()
	c.Revision++
	return s.commit(c)
}

func (s *Store) commit(p *project.Project) error {
	p.SavedAt, p.SavedBy = s.Now().UTC().Format(time.RFC3339), s.host
	b, err := akopfile.MarshalProject(p)
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(s.dir, "project.xml"), b); err != nil {
		return err
	}
	s.p = p
	return nil
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AddFile копіює файл у сховище доказів і повертає відносний шлях та SHA-256.
func (s *Store) AddFile(name string, data []byte) (rel, sum string, err error) {
	if len(data) == 0 {
		return "", "", fmt.Errorf("%w: порожній файл", project.ErrInvalid)
	}
	if len(data) > MaxEvidenceSize {
		return "", "", fmt.Errorf("%w: файл більший за %d МБ", project.ErrInvalid, MaxEvidenceSize>>20)
	}
	h := sha256.Sum256(data)
	sum = hex.EncodeToString(h[:])
	ext := strings.ToLower(filepath.Ext(filepath.Base(name)))
	if len(ext) > 8 || strings.ContainsAny(ext, `/\ `) {
		ext = ""
	}
	rel = "evidence/" + sum[:16] + ext
	return rel, sum, writeAtomic(filepath.Join(s.dir, filepath.FromSlash(rel)), data)
}

// EvidencePath повертає шлях файлу на диску (лише всередині evidence/).
func (s *Store) EvidencePath(rel string) (string, error) {
	if !strings.HasPrefix(rel, "evidence/") || strings.Contains(rel, "..") || strings.ContainsAny(rel[len("evidence/"):], `/\`) {
		return "", fmt.Errorf("%w: шлях доказу", project.ErrInvalid)
	}
	return filepath.Join(s.dir, filepath.FromSlash(rel)), nil
}

// Export створює .akop.
func (s *Store) Export() ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.p == nil {
		return nil, "", ErrNoProject
	}
	now := s.Now()
	b, err := akopfile.Export(s.p, s.host, now, func(rel string) ([]byte, error) {
		path, err := s.EvidencePath(rel)
		if err != nil {
			return nil, err
		}
		return os.ReadFile(path)
	})
	if err != nil {
		return nil, "", err
	}
	name := fmt.Sprintf("akop-%s-r%d.akop", sanitize(s.p.Program.Name), s.p.Revision)
	return b, name, nil
}

func sanitize(n string) string {
	var sb strings.Builder
	for _, r := range n {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			sb.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			sb.WriteRune('-')
		case r > 127:
			sb.WriteRune(r)
		}
		if sb.Len() >= 40 {
			break
		}
	}
	if sb.Len() == 0 {
		return "project"
	}
	return sb.String()
}

// PrepareImport розбирає файл і повертає токен та план злиття (або ознаку іншого проєкту).
type ImportInfo struct {
	Token    string         `json:"token"`
	SameProj bool           `json:"sameProject"`
	HasLocal bool           `json:"hasLocal"`
	Plan     *akopfile.Plan `json:"plan,omitempty"`
	ProgName string         `json:"programName"`
	Revision int            `json:"revision"`
	SavedAt  string         `json:"savedAt"`
	SavedBy  string         `json:"savedBy"`
}

// PrepareImport перевіряє файл і готує імпорт.
func (s *Store) PrepareImport(data []byte) (*ImportInfo, error) {
	in, err := akopfile.Import(data)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	for k, v := range s.pending {
		if now.After(v.expires) {
			delete(s.pending, k)
		}
	}
	tok := newID()
	s.pending[tok] = &pendingImport{in: in, expires: now.Add(30 * time.Minute)}
	info := &ImportInfo{Token: tok, HasLocal: s.p != nil, ProgName: in.Project.Program.Name, Revision: in.Project.Revision,
		SavedAt: in.Project.SavedAt, SavedBy: in.Project.SavedBy}
	if s.p != nil && s.p.ProjectID == in.Project.ProjectID {
		info.SameProj = true
		info.Plan, err = akopfile.Compare(s.p, in, s.FW)
		if err != nil {
			return nil, err
		}
	}
	return info, nil
}

func (s *Store) take(tok string) (*akopfile.Imported, error) {
	pi, ok := s.pending[tok]
	if !ok || s.Now().After(pi.expires) {
		return nil, errors.New("імпорт застарів: завантажте файл ще раз")
	}
	return pi.in, nil
}

// ApplyImport зливає файл у поточний проєкт.
func (s *Store) ApplyImport(tok string, res map[string]akopfile.Resolution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.p == nil {
		return ErrNoProject
	}
	in, err := s.take(tok)
	if err != nil {
		return err
	}
	if err := s.backup(); err != nil {
		return err
	}
	if _, err := s.snapshotLocked(s.p, "Перед злиттям із файлом .akop", SnapImport); err != nil {
		return err
	}
	c, err := clone(s.p)
	if err != nil {
		return err
	}
	files, err := akopfile.Apply(c, in, s.FW, res, s.Now())
	if err != nil {
		return err
	}
	if err := s.writeFiles(files); err != nil {
		return err
	}
	if err := s.commit(c); err != nil {
		return err
	}
	delete(s.pending, tok)
	return nil
}

// ReplaceWithImport відкриває файл як новий проєкт (поточний зберігається в backups/).
func (s *Store) ReplaceWithImport(tok string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, err := s.take(tok)
	if err != nil {
		return err
	}
	if s.p != nil {
		if err := s.backup(); err != nil {
			return err
		}
		if _, err := s.snapshotLocked(s.p, "Перед відкриттям іншого файлу .akop", SnapImport); err != nil {
			return err
		}
	}
	files := map[string][]byte{}
	for k, v := range in.Files {
		if strings.HasPrefix(k, "evidence/") {
			files[k] = v
		}
	}
	if err := s.writeFiles(files); err != nil {
		return err
	}
	np := in.Project
	np.MarkSynced()
	np.Log(s.Now(), "Проєкт відкрито з файлу (ревізія %d, %s)", np.Revision, np.SavedBy)
	np.Revision++
	if err := s.commit(np); err != nil {
		return err
	}
	delete(s.pending, tok)
	return nil
}

func (s *Store) writeFiles(files map[string][]byte) error {
	for rel, data := range files {
		path, err := s.EvidencePath(rel)
		if err != nil {
			return err
		}
		if err := writeAtomic(path, data); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) backup() error {
	if s.p == nil {
		return nil
	}
	b, err := akopfile.MarshalProject(s.p)
	if err != nil {
		return err
	}
	name := filepath.Join(s.dir, "backups", fmt.Sprintf("project-%s-r%d.xml", s.Now().UTC().Format("20060102-150405"), s.p.Revision))
	if err := writeAtomic(name, b); err != nil {
		return err
	}
	ents, _ := os.ReadDir(filepath.Join(s.dir, "backups"))
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for len(names) > 20 {
		_ = os.Remove(filepath.Join(s.dir, "backups", names[0]))
		names = names[1:]
	}
	return nil
}

var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// PutEvidenceText зберігає текст, витягнутий із файлу доказу (кеш для перевірки фактів; у .akop не входить).
func (s *Store) PutEvidenceText(sha, text string) error {
	if !shaRe.MatchString(sha) {
		return fmt.Errorf("%w: некоректна контрольна сума", project.ErrInvalid)
	}
	return writeAtomic(filepath.Join(s.dir, "evtext", sha+".txt"), []byte(text))
}

// EvidenceText повертає збережений текст доказу за контрольною сумою файлу.
func (s *Store) EvidenceText(sha string) (string, bool) {
	if !shaRe.MatchString(sha) {
		return "", false
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "evtext", sha+".txt"))
	if err != nil {
		return "", false
	}
	return string(b), true
}
