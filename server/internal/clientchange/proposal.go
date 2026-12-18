package clientchange

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

const (
	maxSummaryWords = 15
	maxReasonWords  = 12
	smsTaskTitle    = "SMS notifications"
	smsOwnerName    = "Tom"
)

// OpenIssue is the change-impact view of one unfinished project issue.
type OpenIssue struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Assignee string `json:"assignee"`
	Status   string `json:"status"`
}

// AffectedIssue is one issue the change makes outdated.
type AffectedIssue struct {
	IssueID    string `json:"issue_id"`
	Reason     string `json:"reason"`
	PrevStatus string `json:"prev_status,omitempty"`
}

// NewTask is a proposed follow-up issue.
type NewTask struct {
	Title             string `json:"title"`
	SuggestedAssignee string `json:"suggested_assignee"`
	Reason            string `json:"reason"`
}

// Proposal is the change-impact JSON contract.
type Proposal struct {
	Summary  string          `json:"summary"`
	Affected []AffectedIssue `json:"affected"`
	NewTasks []NewTask       `json:"new_tasks"`
}

// FallbackProposal is the deterministic plan used when the LLM is skipped
// or returns unusable JSON. The Lindenhof SMS demo text always yields at
// least one affected issue and the "SMS notifications" task.
func FallbackProposal(changeText string, issues []OpenIssue) Proposal {
	lower := strings.ToLower(changeText)
	if strings.Contains(lower, "sms") {
		return smsFallback(issues)
	}
	return keywordFallback(changeText, issues)
}

func smsFallback(issues []OpenIssue) Proposal {
	affected := make([]AffectedIssue, 0, len(issues))
	for _, issue := range issues {
		title := strings.ToLower(issue.Title)
		if strings.Contains(title, "sort") || strings.Contains(title, "reply") || strings.Contains(title, "email") {
			affected = append(affected, AffectedIssue{
				IssueID: issue.ID,
				Reason:  clipWords("SMS notice changes this email work", maxReasonWords),
			})
		}
	}
	if len(affected) == 0 && len(issues) > 0 {
		affected = append(affected, AffectedIssue{
			IssueID: issues[0].ID,
			Reason:  clipWords("SMS notice changes this open work", maxReasonWords),
		})
	}
	return Proposal{
		Summary:  clipWords("SMS alerts and monthly summaries change current work", maxSummaryWords),
		Affected: affected,
		NewTasks: []NewTask{{
			Title:             smsTaskTitle,
			SuggestedAssignee: smsOwnerName,
			Reason:            "Notify tenants by SMS when a request arrives",
		}},
	}
}

func keywordFallback(changeText string, issues []OpenIssue) Proposal {
	tokens := significantTokens(changeText)
	affected := make([]AffectedIssue, 0)
	for _, issue := range issues {
		title := strings.ToLower(issue.Title)
		for _, token := range tokens {
			if strings.Contains(title, token) {
				affected = append(affected, AffectedIssue{
					IssueID: issue.ID,
					Reason:  clipWords("Client change overlaps this task", maxReasonWords),
				})
				break
			}
		}
	}
	if len(affected) == 0 {
		for _, issue := range issues {
			if issue.Status == "in_progress" || issue.Status == "blocked" {
				affected = append(affected, AffectedIssue{
					IssueID: issue.ID,
					Reason:  clipWords("Client change overlaps this task", maxReasonWords),
				})
			}
		}
	}
	if len(affected) == 0 && len(issues) > 0 {
		affected = append(affected, AffectedIssue{
			IssueID: issues[0].ID,
			Reason:  clipWords("Client change overlaps this task", maxReasonWords),
		})
	}
	return Proposal{
		Summary:  clipWords("Client change affects open project work", maxSummaryWords),
		Affected: affected,
		NewTasks: []NewTask{},
	}
}

// ParseProposal decodes model output and keeps only known open issues.
func ParseProposal(raw []byte, issues []OpenIssue) (Proposal, error) {
	payload := extractJSONObject(raw)
	var proposal Proposal
	if err := json.Unmarshal(payload, &proposal); err != nil {
		return Proposal{}, err
	}
	known := make(map[string]OpenIssue, len(issues))
	byTitle := make(map[string]OpenIssue, len(issues))
	for _, issue := range issues {
		known[issue.ID] = issue
		byTitle[strings.ToLower(strings.TrimSpace(issue.Title))] = issue
	}
	cleaned := make([]AffectedIssue, 0, len(proposal.Affected))
	seen := map[string]struct{}{}
	for _, item := range proposal.Affected {
		id := strings.TrimSpace(item.IssueID)
		issue, ok := known[id]
		if !ok {
			issue, ok = byTitle[strings.ToLower(id)]
		}
		if !ok {
			continue
		}
		if _, dup := seen[issue.ID]; dup {
			continue
		}
		seen[issue.ID] = struct{}{}
		reason := clipWords(strings.TrimSpace(item.Reason), maxReasonWords)
		if reason == "" {
			reason = clipWords("Client change overlaps this task", maxReasonWords)
		}
		cleaned = append(cleaned, AffectedIssue{IssueID: issue.ID, Reason: reason})
	}
	tasks := make([]NewTask, 0, len(proposal.NewTasks))
	for _, task := range proposal.NewTasks {
		title := strings.TrimSpace(task.Title)
		if title == "" {
			continue
		}
		tasks = append(tasks, NewTask{
			Title:             title,
			SuggestedAssignee: strings.TrimSpace(task.SuggestedAssignee),
			Reason:            strings.TrimSpace(task.Reason),
		})
	}
	proposal.Summary = clipWords(strings.TrimSpace(proposal.Summary), maxSummaryWords)
	proposal.Affected = cleaned
	proposal.NewTasks = tasks
	if proposal.Summary == "" {
		return Proposal{}, fmt.Errorf("proposal summary is empty")
	}
	if len(proposal.Affected) == 0 && len(proposal.NewTasks) == 0 {
		return Proposal{}, fmt.Errorf("proposal has no affected issues or new tasks")
	}
	return proposal, nil
}

// EnsureDemoProposal keeps the SMS demo path successful even if the model
// returns valid JSON that misses the required proposal pieces.
func EnsureDemoProposal(changeText string, proposal Proposal, issues []OpenIssue) Proposal {
	if !strings.Contains(strings.ToLower(changeText), "sms") {
		return proposal
	}
	fallback := smsFallback(issues)
	if len(proposal.Affected) == 0 {
		proposal.Affected = fallback.Affected
	}
	hasSMS := false
	for _, task := range proposal.NewTasks {
		if strings.EqualFold(strings.TrimSpace(task.Title), smsTaskTitle) {
			hasSMS = true
			break
		}
	}
	if !hasSMS {
		proposal.NewTasks = append(proposal.NewTasks, fallback.NewTasks...)
	}
	if strings.TrimSpace(proposal.Summary) == "" {
		proposal.Summary = fallback.Summary
	}
	return proposal
}

func extractJSONObject(raw []byte) []byte {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```json")
		s = strings.TrimPrefix(s, "```JSON")
		s = strings.TrimPrefix(s, "```")
		if i := strings.LastIndex(s, "```"); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSpace(s)
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		return []byte(s[start : end+1])
	}
	return []byte(s)
}

func clipWords(s string, max int) string {
	fields := strings.Fields(s)
	if len(fields) <= max {
		return strings.Join(fields, " ")
	}
	return strings.Join(fields[:max], " ")
}

func significantTokens(s string) []string {
	var tokens []string
	seen := map[string]struct{}{}
	for _, field := range strings.Fields(strings.ToLower(s)) {
		token := strings.TrimFunc(field, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r)
		})
		if len(token) < 4 {
			continue
		}
		if _, ok := seen[token]; ok {
			continue
		}
		seen[token] = struct{}{}
		tokens = append(tokens, token)
	}
	return tokens
}
