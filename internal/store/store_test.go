package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"akop/internal/akopfile"
	"akop/internal/framework"
	"akop/internal/project"
)

func open(t *testing.T, host string) *Store {
	t.Helper()
	fw, _ := framework.Load2024()
	s, err := Open(t.TempDir(), host, fw)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { clock = clock.Add(time.Minute); return clock }
	return s
}

func TestCreatePersistReopen(t *testing.T) {
	s := open(t, "PC-A")
	if _, err := s.Get(); !errors.Is(err, ErrNoProject) {
		t.Fatal(err)
	}
	if err := s.Create(project.Program{Name: "ІПЗ", Level: "X"}); err == nil {
		t.Fatal("некоректний рівень має відхилятись")
	}
	if err := s.Create(project.Program{Name: "ІПЗ", Level: "B"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(project.Program{Name: "ще", Level: "B"}); err == nil {
		t.Fatal("повторне створення має відхилятись")
	}
	if err := s.Update(func(p *project.Project, now time.Time) error {
		return p.SetText(s.FW, "1.1", "збережено", now)
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(s.Dir(), "PC-A", s.FW)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s2.Get()
	if p.Text("1.1") != "збережено" || p.Program.Name != "ІПЗ" {
		t.Fatalf("після перевідкриття: %q", p.Text("1.1"))
	}
}

func TestUpdateRollsBackOnError(t *testing.T) {
	s := open(t, "PC")
	_ = s.Create(project.Program{Name: "ІПЗ", Level: "B"})
	err := s.Update(func(p *project.Project, now time.Time) error {
		_ = p.SetText(s.FW, "1.1", "часткова зміна", now)
		return project.ErrInvalid
	})
	if err == nil {
		t.Fatal("очікувалась помилка")
	}
	p, _ := s.Get()
	if p.Text("1.1") != "" {
		t.Fatalf("зміна не відкотилась: %q", p.Text("1.1"))
	}
}

func TestEvidenceFiles(t *testing.T) {
	s := open(t, "PC")
	rel, sum, err := s.AddFile("Положення.PDF", []byte("data"))
	if err != nil || len(sum) != 64 || filepath.Ext(rel) != ".pdf" {
		t.Fatalf("%q %q %v", rel, sum, err)
	}
	path, err := s.EvidencePath(rel)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "data" {
		t.Fatal("вміст не збігається")
	}
	for _, bad := range []string{"evidence/../project.xml", "../x", "evidence/a/b", "project.xml"} {
		if _, err := s.EvidencePath(bad); err == nil {
			t.Fatalf("шлях %q має відхилятись", bad)
		}
	}
	if _, _, err := s.AddFile("x", nil); err == nil {
		t.Fatal("порожній файл має відхилятись")
	}
}

func TestTwoMachinesFlow(t *testing.T) {
	a, b := open(t, "PC-A"), open(t, "PC-B")
	_ = a.Create(project.Program{Name: "ІПЗ", Level: "B"})
	_ = a.Update(func(p *project.Project, now time.Time) error { return p.SetText(a.FW, "1.1", "A1", now) })
	rel, sum, _ := a.AddFile("d.pdf", []byte("PDF"))
	_ = a.Update(func(p *project.Project, now time.Time) error {
		p.Case.Evidence = append(p.Case.Evidence, project.Evidence{ID: "e1", Kind: "FILE", File: rel, SHA256: sum, Title: "Док"})
		return nil
	})
	data, name, err := a.Export()
	if err != nil || name == "" {
		t.Fatal(err)
	}
	// B відкриває файл як новий проєкт
	info, err := b.PrepareImport(data)
	if err != nil || info.HasLocal || info.SameProj {
		t.Fatalf("%+v %v", info, err)
	}
	if err := b.ReplaceWithImport(info.Token); err != nil {
		t.Fatal(err)
	}
	pb, _ := b.Get()
	if pb.Text("1.1") != "A1" || len(pb.Case.Evidence) != 1 {
		t.Fatalf("B: %q", pb.Text("1.1"))
	}
	if _, err := os.Stat(filepath.Join(b.Dir(), filepath.FromSlash(rel))); err != nil {
		t.Fatal("файл доказу не записано:", err)
	}
	// зміни по обидва боки різних полів
	_ = a.Update(func(p *project.Project, now time.Time) error { return p.SetText(a.FW, "1.2", "A-1.2", now) })
	_ = b.Update(func(p *project.Project, now time.Time) error { return p.SetText(b.FW, "1.3.1", "B-1.3.1", now) })
	dataB, _, _ := b.Export()
	info, err = a.PrepareImport(dataB)
	if err != nil || !info.SameProj || len(info.Plan.Conflicts) != 0 {
		t.Fatalf("%+v %v", info, err)
	}
	if err := a.ApplyImport(info.Token, nil); err != nil {
		t.Fatal(err)
	}
	pa, _ := a.Get()
	if pa.Text("1.2") != "A-1.2" || pa.Text("1.3.1") != "B-1.3.1" {
		t.Fatalf("після злиття: %q %q", pa.Text("1.2"), pa.Text("1.3.1"))
	}
	// резервна копія створена
	ents, _ := os.ReadDir(filepath.Join(a.Dir(), "backups"))
	if len(ents) != 1 {
		t.Fatalf("резервних копій: %d", len(ents))
	}
	// токен одноразовий
	if err := a.ApplyImport(info.Token, nil); err == nil {
		t.Fatal("повторне застосування має відхилятись")
	}
	// конфлікт: обидва змінили 1.1
	_ = a.Update(func(p *project.Project, now time.Time) error { return p.SetText(a.FW, "1.1", "A2", now) })
	_ = b.Update(func(p *project.Project, now time.Time) error { return p.SetText(b.FW, "1.1", "B2", now) })
	dataB, _, _ = b.Export()
	info, _ = a.PrepareImport(dataB)
	if len(info.Plan.Conflicts) != 1 {
		t.Fatalf("конфліктів: %d", len(info.Plan.Conflicts))
	}
	if err := a.ApplyImport(info.Token, nil); err == nil {
		t.Fatal("без рішення імпорт має відхилятись")
	}
	if err := a.ApplyImport(info.Token, map[string]akopfile.Resolution{"1.1": {Choice: "incoming"}}); err != nil {
		t.Fatal(err)
	}
	pa, _ = a.Get()
	if pa.Text("1.1") != "B2" {
		t.Fatalf("%q", pa.Text("1.1"))
	}
}
