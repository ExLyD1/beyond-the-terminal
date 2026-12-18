package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/clientchange"
	"github.com/multica-ai/multica/server/internal/logger"
	"github.com/multica-ai/multica/server/internal/projectaccess"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

type createClientChangeRequest struct {
	Text string `json:"text"`
}

// ClientChangeResponse is the pending (or stored) client-scope change.
type ClientChangeResponse struct {
	ID        string          `json:"id"`
	ProjectID string          `json:"project_id"`
	Text      string          `json:"text"`
	Status    string          `json:"status"`
	Proposal  json.RawMessage `json:"proposal"`
	CreatedAt string          `json:"created_at"`
	CreatedBy *string         `json:"created_by"`
}

func clientChangeToResponse(row db.ClientChange) ClientChangeResponse {
	proposal := json.RawMessage(row.Proposal)
	if len(proposal) == 0 {
		proposal = json.RawMessage(`{}`)
	}
	return ClientChangeResponse{
		ID:        uuidToString(row.ID),
		ProjectID: uuidToString(row.ProjectID),
		Text:      row.Text,
		Status:    row.Status,
		Proposal:  proposal,
		CreatedAt: timestampToString(row.CreatedAt),
		CreatedBy: uuidToPtr(row.CreatedBy),
	}
}

// GetProjectClientChange returns the pending client change for a project.
func (h *Handler) GetProjectClientChange(w http.ResponseWriter, r *http.Request) {
	project, ok := h.loadVisibleProject(w, r)
	if !ok {
		return
	}
	row, err := h.Queries.GetPendingClientChange(r.Context(), db.GetPendingClientChangeParams{
		ProjectID:   project.ID,
		WorkspaceID: project.WorkspaceID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "no pending client change")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load client change")
		return
	}
	writeJSON(w, http.StatusOK, clientChangeToResponse(row))
}

// CreateProjectClientChange records a client change, marks affected issues
// blocked, and stores the impact proposal.
func (h *Handler) CreateProjectClientChange(w http.ResponseWriter, r *http.Request) {
	project, ok := h.loadVisibleProject(w, r)
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req createClientChangeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		writeError(w, http.StatusBadRequest, "text is required")
		return
	}

	openIssues, llmIssues, err := h.loadClientChangeIssues(r, project)
	if err != nil {
		slog.Warn("list project issues for client change failed", append(logger.RequestAttrs(r), "error", err)...)
		writeError(w, http.StatusInternalServerError, "failed to load project issues")
		return
	}

	clientRequest := ""
	if project.ClientRequest.Valid {
		clientRequest = project.ClientRequest.String
	}
	proposal := h.proposeClientChange(r, clientRequest, text, llmIssues)
	proposalJSON, err := json.Marshal(proposal)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode proposal")
		return
	}

	if err := h.Queries.DismissPendingClientChanges(r.Context(), db.DismissPendingClientChangesParams{
		ProjectID:   project.ID,
		WorkspaceID: project.WorkspaceID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to replace pending client change")
		return
	}

	createdBy, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}
	row, err := h.Queries.CreateClientChange(r.Context(), db.CreateClientChangeParams{
		ID:          dbid.NewV7(),
		WorkspaceID: project.WorkspaceID,
		ProjectID:   project.ID,
		Text:        text,
		CreatedBy:   createdBy,
		Status:      "pending",
		Proposal:    proposalJSON,
	})
	if err != nil {
		slog.Warn("create client change failed", append(logger.RequestAttrs(r), "error", err)...)
		writeError(w, http.StatusInternalServerError, "failed to save client change")
		return
	}

	issueByID := make(map[string]db.Issue, len(openIssues))
	for _, issue := range openIssues {
		issueByID[uuidToString(issue.ID)] = issue
	}
	actorType, actorID := h.resolveActor(r, userID, uuidToString(project.WorkspaceID))
	for _, affected := range proposal.Affected {
		issue, found := issueByID[affected.IssueID]
		if !found {
			continue
		}
		h.markIssueNeedsInput(r, issue, affected.Reason, actorType, actorID)
	}

	resp := projectToResponse(project)
	h.fillProjectIssueStats(r.Context(), &resp, project)
	resp.ResourceCount = h.loadProjectResourceCount(r.Context(), project.ID)
	h.publish(protocol.EventProjectUpdated, uuidToString(project.WorkspaceID), actorType, actorID, map[string]any{
		"project":       resp,
		"client_change": clientChangeToResponse(row),
	})
	writeJSON(w, http.StatusCreated, clientChangeToResponse(row))
}

func (h *Handler) proposeClientChange(r *http.Request, clientRequest, text string, issues []clientchange.OpenIssue) clientchange.Proposal {
	if clientchange.APIKey() != "" {
		proposal, err := clientchange.Propose(r.Context(), clientRequest, text, issues)
		if err == nil {
			return clientchange.EnsureDemoProposal(text, proposal, issues)
		}
		slog.Warn("client change LLM failed; using fallback", append(logger.RequestAttrs(r), "error", err)...)
	}
	return clientchange.FallbackProposal(text, issues)
}

func (h *Handler) loadClientChangeIssues(r *http.Request, project db.Project) ([]db.Issue, []clientchange.OpenIssue, error) {
	rows, err := h.Queries.ListOpenProjectIssuesForClientChange(r.Context(), db.ListOpenProjectIssuesForClientChangeParams{
		WorkspaceID: project.WorkspaceID,
		ProjectID:   project.ID,
	})
	if err != nil {
		return nil, nil, err
	}
	names := h.clientChangeAssigneeNames(r, project.WorkspaceID)
	issues := make([]db.Issue, 0, len(rows))
	llmIssues := make([]clientchange.OpenIssue, 0, len(rows))
	for _, row := range rows {
		issue, err := h.Queries.GetIssueInWorkspace(r.Context(), db.GetIssueInWorkspaceParams{
			ID:          row.ID,
			WorkspaceID: project.WorkspaceID,
		})
		if err != nil {
			return nil, nil, err
		}
		issues = append(issues, issue)
		assignee := ""
		if row.AssigneeID.Valid {
			assignee = names[uuidToString(row.AssigneeID)]
		}
		llmIssues = append(llmIssues, clientchange.OpenIssue{
			ID:       uuidToString(row.ID),
			Title:    row.Title,
			Assignee: assignee,
			Status:   row.Status,
		})
	}
	return issues, llmIssues, nil
}

func (h *Handler) clientChangeAssigneeNames(r *http.Request, workspaceID pgtype.UUID) map[string]string {
	names := map[string]string{}
	members, err := h.Queries.ListMembersWithUser(r.Context(), workspaceID)
	if err == nil {
		for _, member := range members {
			names[uuidToString(member.UserID)] = member.UserName
		}
	}
	agents, err := h.Queries.ListAgents(r.Context(), workspaceID)
	if err == nil {
		for _, agent := range agents {
			names[uuidToString(agent.ID)] = agent.Name
		}
	}
	return names
}

func (h *Handler) markIssueNeedsInput(r *http.Request, issue db.Issue, reason, actorType, actorID string) {
	updated := issue
	if issue.Status != "blocked" {
		next, err := h.Queries.UpdateIssueStatus(r.Context(), db.UpdateIssueStatusParams{
			ID:          issue.ID,
			Status:      "blocked",
			WorkspaceID: issue.WorkspaceID,
		})
		if err != nil {
			slog.Warn("mark issue blocked for client change failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
			return
		}
		updated = next
	}
	prefix := h.getIssuePrefix(r.Context(), issue.WorkspaceID)
	resp := issueToResponse(updated, prefix)
	h.fillStatusCategory(r.Context(), updated.WorkspaceID, projectaccess.Hidden{}, &resp)
	h.publish(protocol.EventIssueUpdated, uuidToString(issue.WorkspaceID), actorType, actorID, map[string]any{
		"issue":          resp,
		"status_changed": issue.Status != updated.Status,
		"prev_status":    issue.Status,
		"creator_type":   issue.CreatorType,
		"creator_id":     uuidToString(issue.CreatorID),
	})

	reason = strings.TrimSpace(reason)
	if reason == "" {
		return
	}
	created, err := h.Queries.CreateComment(r.Context(), db.CreateCommentParams{
		ID:          dbid.NewV7(),
		IssueID:     issue.ID,
		WorkspaceID: issue.WorkspaceID,
		AuthorType:  "system",
		AuthorID:    pgtype.UUID{Valid: true},
		Content:     reason,
		Type:        "system",
	})
	if err != nil {
		slog.Warn("client change reason comment failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		return
	}
	comment := created.Comment()
	h.publish(protocol.EventCommentCreated, uuidToString(issue.WorkspaceID), "system", "", map[string]any{
		"comment":             commentToResponse(comment, nil, nil),
		"issue_title":         updated.Title,
		"issue_assignee_type": textToPtr(updated.AssigneeType),
		"issue_assignee_id":   uuidToPtr(updated.AssigneeID),
		"issue_status":        updated.Status,
		"issue_revision":      created.IssueRevision,
	})
}
