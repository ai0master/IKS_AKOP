package akopfile

import (
	"testing"

	"akop/internal/project"
)

func TestMergeWorkflow(t *testing.T) {
	local := &project.Project{}
	local.Case.Answers = []project.Answer{{Code: "1.1", Assignee: "Старий", AssigneeAt: "2026-12-01T10:00:00Z"}}
	local.Case.Comments = []project.Comment{{ID: "c1", Code: "1.1", Status: project.CommentOpen, UpdatedAt: "2026-12-01T10:00:00Z", CreatedAt: "2026-12-01T10:00:00Z"}}
	local.Case.Approval = project.Approval{Round: 1, Steps: []project.ApprovalStep{{N: 1, Status: project.StepPending}, {N: 2, Status: project.StepPending}}}

	in := &project.Project{}
	in.Case.Answers = []project.Answer{
		{Code: "1.1", Assignee: "Новий", AssigneeAt: "2026-12-02T10:00:00Z", VerifiedHash: "h", VerifiedAt: "2026-12-02T11:00:00Z", VerifiedBy: "Аудитор"},
		{Code: "1.2", Assignee: "Петренко", AssigneeAt: "2026-12-02T10:00:00Z"},
	}
	in.Case.Comments = []project.Comment{
		{ID: "c1", Code: "1.1", Status: project.CommentResolved, UpdatedAt: "2026-12-02T10:00:00Z", CreatedAt: "2026-12-01T10:00:00Z"},
		{ID: "c2", Code: "1.2", Status: project.CommentOpen, UpdatedAt: "2026-12-02T10:00:00Z", CreatedAt: "2026-12-02T10:00:00Z"},
	}
	in.Case.Approval = project.Approval{Round: 1, Steps: []project.ApprovalStep{{N: 1, Status: project.StepApproved, By: "Керівник"}, {N: 2, Status: project.StepPending}}}
	in.Case.Decision = project.Decision{Recorded: true, Text: "Рішення"}

	mergeWorkflow(local, in)

	a := local.Find("1.1")
	if a.Assignee != "Новий" || a.VerifiedHash != "h" || a.VerifiedBy != "Аудитор" {
		t.Errorf("%+v", a)
	}
	if b := local.Find("1.2"); b == nil || b.Assignee != "Петренко" {
		t.Errorf("поле, якого не було локально: %+v", b)
	}
	if len(local.Case.Comments) != 2 || local.Case.Comments[0].Status != project.CommentResolved {
		t.Errorf("%+v", local.Case.Comments)
	}
	if local.Case.Approval.Steps[0].Status != project.StepApproved {
		t.Errorf("рішення за кроком має перенестись: %+v", local.Case.Approval)
	}
	if !local.Case.Decision.Recorded {
		t.Error("рішення має перенестись")
	}

	// більше коло маршруту перемагає
	in.Case.Approval = project.Approval{Round: 2, Steps: []project.ApprovalStep{{N: 1, Status: project.StepPending}}}
	mergeWorkflow(local, in)
	if local.Case.Approval.Round != 2 || len(local.Case.Approval.Steps) != 1 {
		t.Errorf("%+v", local.Case.Approval)
	}
}
