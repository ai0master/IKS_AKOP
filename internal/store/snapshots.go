package store

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"akop/internal/akopfile"
	"akop/internal/project"
)

// Види знімків.
const (
	SnapManual = "manual" // створив користувач
	SnapAuto   = "auto"   // автоматичний «стан на початок роботи»
	SnapImport = "import" // перед злиттям чи відкриттям файлу .akop
	SnapState  = "state"  // перед зміною стану справи
)

const (
	autoEvery     = 6 * time.Hour // не частіше за один автоматичний знімок на 6 годин
	maxAutoSnaps  = 40            // скільки не-ручних знімків зберігати
	maxManualSnap = 200
	maxSnapName   = 120
)

// Snapshot — метадані знімка стану проєкту.
type Snapshot struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	At       string `json:"at"`
	Revision int    `json:"revision"`
	State    string `json:"state"`
	Filled   int    `json:"filled"` // заповнено полів
	Ready    int    `json:"ready"`  // позначено готовими
}

// ErrNoSnapshot — знімка немає.
var ErrNoSnapshot = errors.New("знімок не знайдено")

var snapIDRe = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{6}$`)

func (s *Store) snapDir() string { return filepath.Join(s.dir, "snapshots") }

// newSnapID дає id, що сортується за часом створення: дата-час, мілісекунди й лічильник (3 hex-цифри).
func (s *Store) newSnapID() string {
	s.snapSeq++
	t := s.Now().UTC()
	return fmt.Sprintf("%s-%03d%03x", t.Format("20060102-150405"), t.Nanosecond()/1e6, s.snapSeq%4096)
}

// snapshotLocked зберігає знімок p. Викликається під s.mu.
func (s *Store) snapshotLocked(p *project.Project, name, kind string) (Snapshot, error) {
	if err := os.MkdirAll(s.snapDir(), 0o755); err != nil {
		return Snapshot{}, err
	}
	b, err := akopfile.MarshalProject(p)
	if err != nil {
		return Snapshot{}, err
	}
	sn := Snapshot{ID: s.newSnapID(), Name: truncName(name), Kind: kind, At: s.Now().UTC().Format(time.RFC3339), Revision: p.Revision, State: p.Case.State}
	for _, a := range p.Case.Answers {
		if strings.TrimSpace(a.Text) != "" {
			sn.Filled++
		}
		if a.Ready {
			sn.Ready++
		}
	}
	if err := writeAtomic(filepath.Join(s.snapDir(), sn.ID+".xml"), b); err != nil {
		return Snapshot{}, err
	}
	mb, _ := json.Marshal(sn)
	if err := writeAtomic(filepath.Join(s.snapDir(), sn.ID+".json"), mb); err != nil {
		return Snapshot{}, err
	}
	s.pruneSnapshots()
	return sn, nil
}

func truncName(n string) string {
	n = strings.TrimSpace(strings.Join(strings.Fields(n), " "))
	if utf8.RuneCountInString(n) > maxSnapName {
		n = string([]rune(n)[:maxSnapName])
	}
	return n
}

// CreateSnapshot зберігає знімок поточного стану.
func (s *Store) CreateSnapshot(name, kind string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.p == nil {
		return Snapshot{}, ErrNoProject
	}
	if kind == "" {
		kind = SnapManual
	}
	if kind == SnapManual && strings.TrimSpace(name) == "" {
		name = "Знімок " + s.Now().Format("02.01.2006 15:04")
	}
	return s.snapshotLocked(s.p, name, kind)
}

// ListSnapshots повертає знімки від найновіших.
func (s *Store) ListSnapshots() []Snapshot {
	ents, err := os.ReadDir(s.snapDir())
	if err != nil {
		return []Snapshot{}
	}
	out := []Snapshot{}
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.snapDir(), e.Name()))
		if err != nil {
			continue
		}
		var sn Snapshot
		if json.Unmarshal(b, &sn) == nil && snapIDRe.MatchString(sn.ID) {
			out = append(out, sn)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

// GetSnapshot повертає проєкт зі знімка.
func (s *Store) GetSnapshot(id string) (*project.Project, Snapshot, error) {
	if !snapIDRe.MatchString(id) {
		return nil, Snapshot{}, ErrNoSnapshot
	}
	mb, err := os.ReadFile(filepath.Join(s.snapDir(), id+".json"))
	if err != nil {
		return nil, Snapshot{}, ErrNoSnapshot
	}
	var sn Snapshot
	if err := json.Unmarshal(mb, &sn); err != nil {
		return nil, Snapshot{}, fmt.Errorf("знімок пошкоджено: %w", err)
	}
	b, err := os.ReadFile(filepath.Join(s.snapDir(), id+".xml"))
	if err != nil {
		return nil, Snapshot{}, ErrNoSnapshot
	}
	var p project.Project
	if err := xml.Unmarshal(b, &p); err != nil {
		return nil, Snapshot{}, fmt.Errorf("знімок пошкоджено: %w", err)
	}
	return &p, sn, nil
}

// DeleteSnapshot видаляє знімок.
func (s *Store) DeleteSnapshot(id string) error {
	if !snapIDRe.MatchString(id) {
		return ErrNoSnapshot
	}
	if _, err := os.Stat(filepath.Join(s.snapDir(), id+".json")); err != nil {
		return ErrNoSnapshot
	}
	_ = os.Remove(filepath.Join(s.snapDir(), id+".xml"))
	return os.Remove(filepath.Join(s.snapDir(), id+".json"))
}

// pruneSnapshots лишає обмежену кількість знімків: ручні й автоматичні рахуються окремо.
func (s *Store) pruneSnapshots() {
	var auto, manual []Snapshot
	for _, sn := range s.ListSnapshots() { // від найновіших
		if sn.Kind == SnapManual {
			manual = append(manual, sn)
		} else {
			auto = append(auto, sn)
		}
	}
	for _, l := range []struct {
		list []Snapshot
		max  int
	}{{auto, maxAutoSnaps}, {manual, maxManualSnap}} {
		for i := l.max; i < len(l.list); i++ {
			_ = s.DeleteSnapshot(l.list[i].ID)
		}
	}
}

// autoSnapshotLocked зберігає знімок поточного стану (до нової зміни), якщо останній автоматичний старший за autoEvery.
func (s *Store) autoSnapshotLocked() {
	if s.p == nil || s.p.Revision < 2 {
		return
	}
	now := s.Now()
	if s.lastAuto.IsZero() {
		for _, sn := range s.ListSnapshots() {
			if sn.Kind == SnapAuto {
				if t, err := time.Parse(time.RFC3339, sn.At); err == nil {
					s.lastAuto = t
				}
				break
			}
		}
		if s.lastAuto.IsZero() {
			s.lastAuto = time.Unix(1, 0)
		}
	}
	if now.Sub(s.lastAuto) < autoEvery {
		return
	}
	if _, err := s.snapshotLocked(s.p, "Стан перед сеансом роботи", SnapAuto); err == nil {
		s.lastAuto = now
	}
}
