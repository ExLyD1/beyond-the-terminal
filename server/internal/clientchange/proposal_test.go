package clientchange

import (
	"strings"
	"testing"
)

func demoIssues() []OpenIssue {
	return []OpenIssue{
		{ID: "0140d083-8506-4282-af55-d4751cddee55", Title: "Sort incoming tenant emails", Assignee: "Tom", Status: "in_progress"},
		{ID: "d93cb3cf-0400-4775-9b21-f359b07f4f82", Title: "Reply drafts from the knowledge base", Assignee: "Sara", Status: "blocked"},
		{ID: "a760d7e7-8ac6-49f6-b511-f23949090432", Title: "Test with 50 real tenant emails", Assignee: "Lena", Status: "todo"},
	}
}

func TestFallbackSMSDemoProposal(t *testing.T) {
	change := "Also notify tenants by SMS when their request is received, and send email summaries only once a month."
	proposal := FallbackProposal(change, demoIssues())
	if len(proposal.Affected) < 1 {
		t.Fatalf("expected at least one affected issue, got %#v", proposal.Affected)
	}
	for _, item := range proposal.Affected {
		if item.Reason == "" {
			t.Fatalf("affected issue %s missing reason", item.IssueID)
		}
		if n := len(strings.Fields(item.Reason)); n > 12 {
			t.Fatalf("reason %q has %d words", item.Reason, n)
		}
	}
	found := false
	for _, task := range proposal.NewTasks {
		if task.Title == "SMS notifications" {
			found = true
			if task.SuggestedAssignee != "Tom" {
				t.Fatalf("suggested assignee = %q, want Tom", task.SuggestedAssignee)
			}
		}
	}
	if !found {
		t.Fatalf("missing SMS notifications task: %#v", proposal.NewTasks)
	}
}

func TestParseProposalRejectsBadJSON(t *testing.T) {
	if _, err := ParseProposal([]byte("not json"), demoIssues()); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestEnsureDemoProposalFillsSMSTask(t *testing.T) {
	change := "Also notify tenants by SMS when their request is received, and send email summaries only once a month."
	got := EnsureDemoProposal(change, Proposal{Summary: "Scope changed"}, demoIssues())
	if len(got.Affected) < 1 {
		t.Fatal("expected affected issues")
	}
	found := false
	for _, task := range got.NewTasks {
		if task.Title == "SMS notifications" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected SMS notifications task")
	}
}
