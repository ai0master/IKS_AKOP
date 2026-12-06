// Package akopfile реалізує файл проєкту .akop (ZIP: manifest.json, project.xml, evidence/*)
// та злиття двох копій проєкту.
package akopfile

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"

	"akop/internal/project"
)

// FormatVersion — версія контейнера.
const FormatVersion = 1

const (
	maxTotal = 1 << 30 // 1 ГБ у розпакованому вигляді
	maxXML   = 64 << 20
)

// Manifest — manifest.json.
type Manifest struct {
	Format        string            `json:"format"`
	FormatVersion int               `json:"formatVersion"`
	SchemaVersion int               `json:"schemaVersion"`
	ProjectID     string            `json:"projectId"`
	Revision      int               `json:"revision"`
	ExportedAt    string            `json:"exportedAt"`
	ExportedBy    string            `json:"exportedBy"`
	Files         map[string]string `json:"files"` // шлях → sha256
}

// Imported — розібраний файл.
type Imported struct {
	Manifest Manifest
	Project  *project.Project
	Files    map[string][]byte // ключ — шлях усередині архіву, напр. evidence/ab12.pdf
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// MarshalProject серіалізує проєкт у XML.
func MarshalProject(p *project.Project) ([]byte, error) {
	b, err := xml.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), b...), nil
}

// Export створює .akop. evidence повертає вміст файлу доказу за шляхом із project.xml.
func Export(p *project.Project, host string, now time.Time, evidence func(rel string) ([]byte, error)) ([]byte, error) {
	cp := *p
	cp.SavedAt, cp.SavedBy = now.UTC().Format(time.RFC3339), host
	xmlb, err := MarshalProject(&cp)
	if err != nil {
		return nil, err
	}
	man := Manifest{Format: "akop", FormatVersion: FormatVersion, SchemaVersion: project.SchemaVersion, ProjectID: p.ProjectID,
		Revision: p.Revision, ExportedAt: cp.SavedAt, ExportedBy: host, Files: map[string]string{"project.xml": sum(xmlb)}}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name string, b []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
	seen := map[string]bool{}
	var files []struct {
		name string
		data []byte
	}
	for _, e := range p.Case.Evidence {
		if e.Kind != "FILE" {
			continue
		}
		for _, rel := range evidenceFiles(e) {
			if rel == "" || seen[rel] {
				continue
			}
			seen[rel] = true
			if evidence == nil {
				return nil, errors.New("немає джерела файлів доказів")
			}
			b, err := evidence(rel)
			if err != nil {
				return nil, fmt.Errorf("доказ %s: %w", e.ID, err)
			}
			man.Files[rel] = sum(b)
			files = append(files, struct {
				name string
				data []byte
			}{rel, b})
		}
	}
	mb, _ := json.MarshalIndent(man, "", "  ")
	if err := put("manifest.json", mb); err != nil {
		return nil, err
	}
	if err := put("project.xml", xmlb); err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	for _, f := range files {
		if err := put(f.name, f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// evidenceFiles повертає поточний файл доказу та файли його попередніх версій.
func evidenceFiles(e project.Evidence) []string {
	out := []string{e.File}
	for _, v := range e.Versions {
		out = append(out, v.File)
	}
	return out
}

func safeName(n string) bool {
	if n == "manifest.json" || n == "project.xml" {
		return true
	}
	if !strings.HasPrefix(n, "evidence/") || strings.Contains(n, "..") || strings.Contains(n, "\\") {
		return false
	}
	return path.Base(n) == strings.TrimPrefix(n, "evidence/") && path.Base(n) != "." && path.Base(n) != ""
}

// Import читає й перевіряє .akop.
func Import(data []byte) (*Imported, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("не є файлом проєкту: %w", err)
	}
	files := map[string][]byte{}
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !safeName(f.Name) {
			return nil, fmt.Errorf("недопустиме ім'я у файлі проєкту: %q", f.Name)
		}
		total += int64(f.UncompressedSize64)
		if total > maxTotal || (f.Name == "project.xml" && f.UncompressedSize64 > maxXML) {
			return nil, errors.New("файл проєкту завеликий")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, int64(f.UncompressedSize64)+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		files[f.Name] = b
	}
	mb, ok := files["manifest.json"]
	if !ok {
		return nil, errors.New("немає manifest.json")
	}
	var man Manifest
	if err := json.Unmarshal(mb, &man); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	if man.Format != "akop" {
		return nil, errors.New("невідомий формат файлу")
	}
	if man.FormatVersion > FormatVersion || man.SchemaVersion > project.SchemaVersion {
		return nil, fmt.Errorf("файл створено новішою версією програми (формат %d, схема %d)", man.FormatVersion, man.SchemaVersion)
	}
	for name, h := range man.Files {
		b, ok := files[name]
		if !ok {
			return nil, fmt.Errorf("у файлі немає %s", name)
		}
		if sum(b) != h {
			return nil, fmt.Errorf("контрольна сума не збігається: %s", name)
		}
	}
	xb, ok := files["project.xml"]
	if !ok {
		return nil, errors.New("немає project.xml")
	}
	var p project.Project
	if err := xml.Unmarshal(xb, &p); err != nil {
		return nil, fmt.Errorf("project.xml: %w", err)
	}
	if p.ProjectID == "" || p.ProjectID != man.ProjectID {
		return nil, errors.New("ідентифікатор проєкту в manifest і project.xml не збігається")
	}
	for _, e := range p.Case.Evidence {
		if e.Kind == "FILE" {
			for _, v := range e.Versions {
				if _, ok := files[v.File]; !ok {
					return nil, fmt.Errorf("доказ %s: файл попередньої версії %s відсутній", e.ID, v.File)
				}
			}
			if _, ok := files[e.File]; !ok {
				return nil, fmt.Errorf("доказ %s: файл %s відсутній", e.ID, e.File)
			}
		}
	}
	return &Imported{Manifest: man, Project: &p, Files: files}, nil
}
