package akopfile

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"akop/internal/framework"
	"akop/internal/project"
)

var base = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func at(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }

func setup(t *testing.T) (*project.Project, *framework.Framework) {
	t.Helper()
	fw, err := framework.Load2024()
	if err != nil {
		t.Fatal(err)
	}
	p := project.New("proj-1", project.Program{EdboID: "42", Name: "ІПЗ", Level: "B"}, fw, at(0))
	return p, fw
}

// open імітує відкриття файлу на іншому ПК як нового проєкту.
func open(t *testing.T, p *project.Project, now time.Time) *project.Project {
	t.Helper()
	b, err := Export(p, "PC", now, func(string) ([]byte, error) { return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	in, err := Import(b)
	if err != nil {
		t.Fatal(err)
	}
	in.Project.MarkSynced()
	return in.Project
}

func exchange(t *testing.T, from, to *project.Project, fw *framework.Framework, now time.Time, res map[string]Resolution) *Plan {
	t.Helper()
	b, err := Export(from, "PC", now, func(string) ([]byte, error) { return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	in, err := Import(b)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := Compare(to, in, fw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(to, in, fw, res, now); err != nil {
		t.Fatalf("apply: %v (конфліктів: %d)", err, len(pl.Conflicts))
	}
	return pl
}

func TestRoundTrip(t *testing.T) {
	p, fw := setup(t)
	_ = p.SetText(fw, "1.1", "Текст <b>& «лапки»</b>", at(1))
	_ = p.SetReady(fw, "1.1", true, at(2))
	p.Case.Evidence = append(p.Case.Evidence, project.Evidence{ID: "e1", Kind: "FILE", File: "evidence/ab12.pdf", SHA256: "x", Title: "Док"})
	b, err := Export(p, "PC-1", at(3), func(rel string) ([]byte, error) { return []byte("PDF-DATA"), nil })
	if err != nil {
		t.Fatal(err)
	}
	in, err := Import(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := in.Project.Text("1.1"); got != "Текст <b>& «лапки»</b>" {
		t.Fatalf("текст: %q", got)
	}
	if string(in.Files["evidence/ab12.pdf"]) != "PDF-DATA" {
		t.Fatal("файл доказу втрачено")
	}
	if in.Project.SavedBy != "PC-1" || in.Manifest.Revision != p.Revision {
		t.Fatalf("метадані: %+v", in.Manifest)
	}
}

func TestImportRejectsTamperAndZipSlip(t *testing.T) {
	p, _ := setup(t)
	b, _ := Export(p, "PC", at(1), nil)
	zr, _ := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	// 1) підміна project.xml
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		w, _ := zw.Create(f.Name)
		rc, _ := f.Open()
		var data bytes.Buffer
		data.ReadFrom(rc)
		rc.Close()
		s := data.String()
		if f.Name == "project.xml" {
			s = strings.Replace(s, "ІПЗ", "ХХХ", 1)
		}
		w.Write([]byte(s))
	}
	zw.Close()
	if _, err := Import(buf.Bytes()); err == nil || !strings.Contains(err.Error(), "контрольна сума") {
		t.Fatalf("очікувалась помилка контрольної суми: %v", err)
	}
	// 2) небезпечне ім'я
	buf.Reset()
	zw = zip.NewWriter(&buf)
	w, _ := zw.Create("evidence/../../evil.exe")
	w.Write([]byte("x"))
	zw.Close()
	if _, err := Import(buf.Bytes()); err == nil || !strings.Contains(err.Error(), "недопустиме ім'я") {
		t.Fatalf("zip slip: %v", err)
	}
	// 3) не архів
	if _, err := Import([]byte("не zip")); err == nil {
		t.Fatal("очікувалась помилка")
	}
}

func TestMergeScenarios(t *testing.T) {
	a, fw := setup(t)
	_ = a.SetText(fw, "1.1", "спільний", at(1))
	_ = a.SetText(fw, "1.2", "A-початок", at(1))
	b := open(t, a, at(2)) // ПК B стартує з копії A

	// 1) змінює лише A → B отримує зміну без конфліктів
	_ = a.SetText(fw, "1.1", "правка A", at(3))
	pl := exchange(t, a, b, fw, at(4), nil)
	if len(pl.Conflicts) != 0 || b.Text("1.1") != "правка A" {
		t.Fatalf("сценарій 1: %+v text=%q", pl, b.Text("1.1"))
	}
	// 2) змінює лише B → A отримує зміну
	_ = b.SetText(fw, "1.2", "правка B", at(5))
	pl = exchange(t, b, a, fw, at(6), nil)
	if len(pl.Conflicts) != 0 || a.Text("1.2") != "правка B" {
		t.Fatalf("сценарій 2: %+v text=%q", pl, a.Text("1.2"))
	}
	// 3) обидва змінили одне поле → конфлікт; без рішення Apply відмовляє
	_ = a.SetText(fw, "1.1", "A: нова версія", at(7))
	_ = b.SetText(fw, "1.1", "B: нова версія", at(8))
	bb, _ := Export(b, "PC", at(9), nil)
	in, _ := Import(bb)
	pl2, err := Compare(a, in, fw)
	if err != nil || len(pl2.Conflicts) != 1 || pl2.Conflicts[0].Code != "1.1" {
		t.Fatalf("сценарій 3: %v %+v", err, pl2)
	}
	if _, err := Apply(a, in, fw, nil, at(9)); err == nil {
		t.Fatal("Apply без рішення мав відмовити")
	}
	if _, err := Apply(a, in, fw, map[string]Resolution{"1.1": {Choice: "custom", Text: "об'єднаний"}}, at(10)); err != nil {
		t.Fatal(err)
	}
	if a.Text("1.1") != "об'єднаний" || a.Find("1.1").Ready {
		t.Fatalf("після об'єднання: %+v", a.Find("1.1"))
	}
	// 4) застарілий файл не відкочує нові дані
	stale, _ := Export(b, "PC", at(11), nil) // b ще має "B: нова версія"
	in2, _ := Import(stale)
	if _, err := Apply(a, in2, fw, nil, at(12)); err != nil {
		// це знову конфлікт, бо a змінено об'єднанням, а b — ні; розв'яжемо "local"
		if _, err := Apply(a, in2, fw, map[string]Resolution{"1.1": {Choice: "local"}}, at(12)); err != nil {
			t.Fatal(err)
		}
	}
	if a.Text("1.1") != "об'єднаний" {
		t.Fatalf("застарілий файл відкотив текст: %q", a.Text("1.1"))
	}
}

func TestFreshMachineTakesEverything(t *testing.T) {
	a, fw := setup(t)
	_ = a.SetText(fw, "1.1", "текст", at(1))
	b := project.New("proj-1", project.Program{}, fw, at(2)) // порожній локальний проєкт із тим самим id
	pl := exchange(t, a, b, fw, at(3), nil)
	if len(pl.Conflicts) != 0 || b.Text("1.1") != "текст" || b.Program.Name != "ІПЗ" {
		t.Fatalf("%+v %q %+v", pl, b.Text("1.1"), b.Program)
	}
}

func TestOtherProjectRejected(t *testing.T) {
	a, fw := setup(t)
	b := project.New("other", project.Program{Name: "x", Level: "B"}, fw, at(1))
	bb, _ := Export(b, "PC", at(2), nil)
	in, _ := Import(bb)
	if _, err := Compare(a, in, fw); err == nil {
		t.Fatal("очікувалась помилка іншого проєкту")
	}
}

func TestMarksSurviveOnlyIfTextMatches(t *testing.T) {
	a, fw := setup(t)
	_ = a.SetText(fw, "1.1", "текст", at(1))
	_ = a.SetMark(fw, "1.1", true, at(2))
	b := open(t, a, at(3))
	if len(b.Case.Marks) != 1 {
		t.Fatal("позначка має переїхати у файлі")
	}
	_ = b.SetText(fw, "1.1", "змінений текст", at(4)) // позначка скинута
	pl := exchange(t, a, b, fw, at(5), nil)
	_ = pl
	if len(b.Case.Marks) != 0 {
		t.Fatalf("локальний текст змінений — позначка не має відновитись: %+v", b.Case.Marks)
	}
}

func TestMergeFacts(t *testing.T) {
	a, fw := setup(t)
	b := open(t, a, at(1))
	// на ПК B свій доказ із тим самим id, що й на ПК A, але інший вміст
	b.Case.Evidence = append(b.Case.Evidence, project.Evidence{ID: "e1", Kind: "URL", URL: "https://b.example", SHA256: "bbb", Title: "B"})
	b.Case.Facts = append(b.Case.Facts, project.Fact{ID: "fb", Answer: "1.1", Evidence: "e1", Claim: "факт B"})
	a.Case.Evidence = append(a.Case.Evidence,
		project.Evidence{ID: "e1", Kind: "URL", URL: "https://a.example", SHA256: "aaa", Title: "A"},
		project.Evidence{ID: "e2", Kind: "URL", URL: "https://a2.example", SHA256: "a2", Title: "A2"})
	a.Case.Facts = append(a.Case.Facts,
		project.Fact{ID: "fa1", Answer: "1.1", Evidence: "e1", Claim: "факт A про e1"},
		project.Fact{ID: "fa2", Answer: "1.2", Evidence: "e2", Claim: "факт A про e2"},
		project.Fact{ID: "fx", Answer: "1.2", Evidence: "немає", Claim: "сирота"})
	exchange(t, a, b, fw, at(3), nil)
	got := map[string]project.Fact{}
	for _, f := range b.Case.Facts {
		got[f.ID] = f
	}
	if len(got) != 3 || got["fb"].Evidence != "e1" {
		t.Fatalf("факти після злиття: %+v", b.Case.Facts)
	}
	if got["fa1"].Evidence != "e1-i" {
		t.Fatalf("факт A має вказувати на перейменований доказ e1-i: %+v", got["fa1"])
	}
	if got["fa2"].Evidence != "e2" {
		t.Fatalf("%+v", got["fa2"])
	}
	if _, ok := got["fx"]; ok {
		t.Fatal("факт без доказу не переноситься")
	}
	// повторний обмін нічого не дублює
	exchange(t, a, b, fw, at(5), nil)
	if len(b.Case.Facts) != 3 {
		t.Fatalf("дублі: %d", len(b.Case.Facts))
	}
}

func TestMergeRemarks(t *testing.T) {
	a, fw := setup(t)
	b := open(t, a, at(1))
	a.Case.Expert = project.ExpertInfo{GERFile: "ger.pdf", GERDecision: "умовну акредитацію", Levels: []project.CritLevel{{N: 1, EG: "B", GER: "E"}, {N: 2, EG: "B"}}}
	b.Case.Expert = project.ExpertInfo{Levels: []project.CritLevel{{N: 1, EG: "B"}}}
	a.Case.Facts = append(a.Case.Facts, project.Fact{ID: "fa", Answer: "1.1", Evidence: "e", Claim: "x"})
	a.Case.Evidence = append(a.Case.Evidence, project.Evidence{ID: "e", Kind: "URL", URL: "https://x.example", SHA256: "s", Title: "E"})
	a.Case.Remarks = []project.Remark{
		{ID: "r1", Source: "ger", Criterion: 1, Kind: "defect", Status: "done", Text: "t1", Action: "A зробив", UpdatedAt: "2026-02-01T10:00:00Z", FactIDs: []string{"fa", "немає"}},
		{ID: "r2", Source: "ger", Criterion: 2, Kind: "recommendation", Status: "open", Text: "t2", UpdatedAt: "2026-01-01T10:00:00Z"},
	}
	b.Case.Remarks = []project.Remark{
		{ID: "r1", Source: "ger", Criterion: 1, Kind: "defect", Status: "progress", Text: "t1", Action: "B почав", UpdatedAt: "2026-01-15T10:00:00Z"},
		{ID: "r2", Source: "ger", Criterion: 2, Kind: "recommendation", Status: "done", Text: "t2", Action: "B закрив", UpdatedAt: "2026-03-01T10:00:00Z"},
		{ID: "r3", Source: "own", Criterion: 3, Kind: "own", Status: "open", Text: "t3", UpdatedAt: "2026-01-01T10:00:00Z"},
	}
	exchange(t, a, b, fw, at(3), nil)
	got := map[string]project.Remark{}
	for _, r := range b.Case.Remarks {
		got[r.ID] = r
	}
	if len(got) != 3 {
		t.Fatalf("%+v", b.Case.Remarks)
	}
	if got["r1"].Action != "A зробив" || got["r1"].Status != "done" {
		t.Fatalf("новіша правка A має перемогти: %+v", got["r1"])
	}
	if len(got["r1"].FactIDs) != 1 || got["r1"].FactIDs[0] != "fa" {
		t.Fatalf("посилання на неіснуючий факт має зникнути: %+v", got["r1"].FactIDs)
	}
	if got["r2"].Action != "B закрив" {
		t.Fatalf("новіша локальна правка має лишитись: %+v", got["r2"])
	}
	ex := b.Case.Expert
	if ex.GERFile != "ger.pdf" || len(ex.Levels) != 2 || ex.Levels[0].GER != "E" {
		t.Fatalf("відомості про документи: %+v", ex)
	}
	exchange(t, a, b, fw, at(5), nil)
	if len(b.Case.Remarks) != 3 {
		t.Fatalf("дублі: %d", len(b.Case.Remarks))
	}
}
