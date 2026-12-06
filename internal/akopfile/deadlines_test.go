package akopfile

import (
	"testing"

	"akop/internal/project"
)

func TestMergeDeadlines(t *testing.T) {
	local := &project.Project{}
	local.Case.Deadlines = []project.Deadline{
		{ID: "a", Date: "2026-12-10", Title: "Локальний новіший", UpdatedAt: "2026-12-03T10:00:00Z"},
		{ID: "b", Date: "2026-12-11", Title: "Старий локальний", UpdatedAt: "2026-12-01T10:00:00Z"},
		{ID: "c", Date: "2026-12-12", Title: "Однаковий час", UpdatedAt: "2026-12-02T10:00:00Z"},
	}
	in := &project.Project{}
	in.Case.Deadlines = []project.Deadline{
		{ID: "a", Date: "2026-12-99", Title: "Вхідний старіший", UpdatedAt: "2026-12-02T10:00:00Z"},
		{ID: "b", Date: "2026-12-11", Title: "Видалено на іншому ПК", Deleted: true, UpdatedAt: "2026-12-03T10:00:00Z"},
		{ID: "c", Date: "2026-12-12", Title: "Вхідний із тим самим часом", UpdatedAt: "2026-12-02T10:00:00Z"},
		{ID: "d", Date: "2026-12-13", Title: "Новий", UpdatedAt: "2026-12-03T11:00:00Z"},
	}
	mergeDeadlines(local, in)
	got := map[string]project.Deadline{}
	for _, d := range local.Case.Deadlines {
		got[d.ID] = d
	}
	if len(got) != 4 {
		t.Fatalf("%d записів", len(got))
	}
	if got["a"].Title != "Локальний новіший" {
		t.Error("локальний новіший має лишитися")
	}
	if !got["b"].Deleted {
		t.Error("видалення з новішого боку має поширитись")
	}
	if got["c"].Title != "Однаковий час" {
		t.Error("при рівності перемагає локальний")
	}
	if got["d"].Title != "Новий" {
		t.Error("новий термін має додатися")
	}
}
