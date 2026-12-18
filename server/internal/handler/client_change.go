package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/clientchange"
	"github.com/multica-ai/multica/server/internal/logger"
	"github.com/multica-ai/multica/server/internal/projectaccess"
	"github.com/multica-ai/multica/server/internal/util"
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
	issueByID := make(map[string]db.Issue, len(openIssues))
	for _, issue := range openIssues {
		issueByID[uuidToString(issue.ID)] = issue
	}
	for i, affected := range proposal.Affected {
		if issue, found := issueByID[affected.IssueID]; found {
			proposal.Affected[i].PrevStatus = issue.Status
		}
	}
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
	reason = strings.TrimSpace(reason)
	if reason != "" {
		value, err := json.Marshal(reason)
		if err == nil {
			if _, err := h.Queries.SetIssueMetadataKey(r.Context(), db.SetIssueMetadataKeyParams{
				Key:         "impact_reason",
				Value:       value,
				ID:          issue.ID,
				WorkspaceID: issue.WorkspaceID,
			}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				slog.Warn("store client change reason failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
			} else if reloaded, err := h.Queries.GetIssueInWorkspace(r.Context(), db.GetIssueInWorkspaceParams{
				ID:          issue.ID,
				WorkspaceID: issue.WorkspaceID,
			}); err == nil {
				updated = reloaded
			}
		}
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

func (h *Handler) loadClientChange(w http.ResponseWriter, r *http.Request) (db.ClientChange, db.Project, bool) {
	workspaceID := h.resolveWorkspaceID(r)
	changeID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "client change id")
	if !ok {
		return db.ClientChange{}, db.Project{}, false
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return db.ClientChange{}, db.Project{}, false
	}
	row, err := h.Queries.GetClientChange(r.Context(), db.GetClientChangeParams{
		ID:          changeID,
		WorkspaceID: wsUUID,
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "client change not found")
		return db.ClientChange{}, db.Project{}, false
	}
	project, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{
		ID:          row.ProjectID,
		WorkspaceID: wsUUID,
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return db.ClientChange{}, db.Project{}, false
	}
	if !h.requireProjectVisible(w, r, workspaceID, project.ID, http.StatusNotFound, "project not found") {
		return db.ClientChange{}, db.Project{}, false
	}
	return row, project, true
}

// ApplyClientChange creates the proposed tasks, returns affected issues to
// in progress, and marks the change applied.
func (h *Handler) ApplyClientChange(w http.ResponseWriter, r *http.Request) {
	row, project, ok := h.loadClientChange(w, r)
	if !ok {
		return
	}
	if row.Status != "pending" {
		writeError(w, http.StatusConflict, "client change is not pending")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	creatorID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}
	var proposal clientchange.Proposal
	if err := json.Unmarshal(row.Proposal, &proposal); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read proposal")
		return
	}
	actorType, actorID := h.resolveActor(r, userID, uuidToString(project.WorkspaceID))
	for _, task := range proposal.NewTasks {
		title := strings.TrimSpace(task.Title)
		if title == "" {
			continue
		}
		if err := h.createProposedIssue(r, project, title, task.SuggestedAssignee, creatorID, actorType, actorID); err != nil {
			slog.Warn("create proposed issue failed", append(logger.RequestAttrs(r), "error", err, "title", title)...)
			writeError(w, http.StatusInternalServerError, "failed to create proposed task")
			return
		}
	}
	for _, affected := range proposal.Affected {
		issueID, err := util.ParseUUID(affected.IssueID)
		if err != nil {
			continue
		}
		issue, err := h.Queries.GetIssueInWorkspace(r.Context(), db.GetIssueInWorkspaceParams{
			ID:          issueID,
			WorkspaceID: project.WorkspaceID,
		})
		if err != nil {
			continue
		}
		h.reopenAffectedIssue(r, issue, actorType, actorID)
	}
	updated, err := h.Queries.SetClientChangeStatus(r.Context(), db.SetClientChangeStatusParams{
		ID:          row.ID,
		WorkspaceID: row.WorkspaceID,
		Status:      "applied",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to apply client change")
		return
	}
	h.publishClientChange(r, project, updated, actorType, actorID)
	writeJSON(w, http.StatusOK, clientChangeToResponse(updated))
}

// DismissClientChange restores affected issue statuses and marks the change dismissed.
func (h *Handler) DismissClientChange(w http.ResponseWriter, r *http.Request) {
	row, project, ok := h.loadClientChange(w, r)
	if !ok {
		return
	}
	if row.Status != "pending" {
		writeError(w, http.StatusConflict, "client change is not pending")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var proposal clientchange.Proposal
	if err := json.Unmarshal(row.Proposal, &proposal); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read proposal")
		return
	}
	actorType, actorID := h.resolveActor(r, userID, uuidToString(project.WorkspaceID))
	for _, affected := range proposal.Affected {
		issueID, err := util.ParseUUID(affected.IssueID)
		if err != nil {
			continue
		}
		issue, err := h.Queries.GetIssueInWorkspace(r.Context(), db.GetIssueInWorkspaceParams{
			ID:          issueID,
			WorkspaceID: project.WorkspaceID,
		})
		if err != nil {
			continue
		}
		h.restoreDismissedIssue(r, issue, affected.PrevStatus, actorType, actorID)
	}
	updated, err := h.Queries.SetClientChangeStatus(r.Context(), db.SetClientChangeStatusParams{
		ID:          row.ID,
		WorkspaceID: row.WorkspaceID,
		Status:      "dismissed",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to dismiss client change")
		return
	}
	h.publishClientChange(r, project, updated, actorType, actorID)
	writeJSON(w, http.StatusOK, clientChangeToResponse(updated))
}

func (h *Handler) createProposedIssue(r *http.Request, project db.Project, title, suggested string, creatorID pgtype.UUID, actorType, actorID string) error {
	number, err := h.Queries.IncrementIssueCounter(r.Context(), project.WorkspaceID)
	if err != nil {
		return err
	}
	assigneeType, assigneeID := h.resolveSuggestedAssignee(r, project.WorkspaceID, suggested)
	created, err := h.Queries.CreateIssue(r.Context(), db.CreateIssueParams{
		WorkspaceID:  project.WorkspaceID,
		Title:        title,
		Status:       "todo",
		Priority:     "none",
		AssigneeType: assigneeType,
		AssigneeID:   assigneeID,
		CreatorType:  "member",
		CreatorID:    creatorID,
		Position:     0,
		Number:       number,
		ProjectID:    project.ID,
		ID:           dbid.NewV7(),
	})
	if err != nil {
		return err
	}
	prefix := h.getIssuePrefix(r.Context(), project.WorkspaceID)
	resp := issueToResponse(created, prefix)
	h.fillStatusCategory(r.Context(), created.WorkspaceID, projectaccess.Hidden{}, &resp)
	h.publish(protocol.EventIssueCreated, uuidToString(project.WorkspaceID), actorType, actorID, map[string]any{
		"issue": resp,
	})
	return nil
}

func (h *Handler) resolveSuggestedAssignee(r *http.Request, workspaceID pgtype.UUID, suggested string) (pgtype.Text, pgtype.UUID) {
	suggested = strings.TrimSpace(suggested)
	if suggested == "" {
		return pgtype.Text{}, pgtype.UUID{}
	}
	if id, err := util.ParseUUID(suggested); err == nil {
		return pgtype.Text{String: "member", Valid: true}, id
	}
	members, err := h.Queries.ListMembersWithUser(r.Context(), workspaceID)
	if err != nil {
		return pgtype.Text{}, pgtype.UUID{}
	}
	for _, member := range members {
		if strings.EqualFold(member.UserName, suggested) {
			return pgtype.Text{String: "member", Valid: true}, member.UserID
		}
	}
	return pgtype.Text{}, pgtype.UUID{}
}

func (h *Handler) reopenAffectedIssue(r *http.Request, issue db.Issue, actorType, actorID string) {
	updated := issue
	if issue.Status != "in_progress" {
		next, err := h.Queries.UpdateIssueStatus(r.Context(), db.UpdateIssueStatusParams{
			ID:          issue.ID,
			Status:      "in_progress",
			WorkspaceID: issue.WorkspaceID,
		})
		if err != nil {
			slog.Warn("reopen affected issue failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
			return
		}
		updated = next
	}
	h.clearImpactReason(r, &updated)
	h.setIssueNote(r, &updated, "scope_note", "Scope updated")
	h.publishIssueUpdated(r, issue, updated, actorType, actorID)
	h.addSystemComment(r, updated, "Scope updated")
}

func (h *Handler) restoreDismissedIssue(r *http.Request, issue db.Issue, prevStatus, actorType, actorID string) {
	updated := issue
	prevStatus = strings.TrimSpace(prevStatus)
	if prevStatus != "" && prevStatus != issue.Status && issue.Status == "blocked" {
		next, err := h.Queries.UpdateIssueStatus(r.Context(), db.UpdateIssueStatusParams{
			ID:          issue.ID,
			Status:      prevStatus,
			WorkspaceID: issue.WorkspaceID,
		})
		if err != nil {
			slog.Warn("restore dismissed issue failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		} else {
			updated = next
		}
	}
	h.clearImpactReason(r, &updated)
	if _, err := h.Queries.DeleteIssueMetadataKey(r.Context(), db.DeleteIssueMetadataKeyParams{
		Key:         "scope_note",
		ID:          updated.ID,
		WorkspaceID: updated.WorkspaceID,
	}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Warn("clear scope note failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(updated.ID))...)
	}
	h.publishIssueUpdated(r, issue, updated, actorType, actorID)
}

func (h *Handler) setIssueNote(r *http.Request, issue *db.Issue, key, note string) {
	value, err := json.Marshal(note)
	if err != nil {
		return
	}
	if _, err := h.Queries.SetIssueMetadataKey(r.Context(), db.SetIssueMetadataKeyParams{
		Key:         key,
		Value:       value,
		ID:          issue.ID,
		WorkspaceID: issue.WorkspaceID,
	}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Warn("store issue note failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		return
	}
	if reloaded, err := h.Queries.GetIssueInWorkspace(r.Context(), db.GetIssueInWorkspaceParams{
		ID:          issue.ID,
		WorkspaceID: issue.WorkspaceID,
	}); err == nil {
		*issue = reloaded
	}
}

func (h *Handler) clearImpactReason(r *http.Request, issue *db.Issue) {
	if _, err := h.Queries.DeleteIssueMetadataKey(r.Context(), db.DeleteIssueMetadataKeyParams{
		Key:         "impact_reason",
		ID:          issue.ID,
		WorkspaceID: issue.WorkspaceID,
	}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Warn("clear impact reason failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		return
	}
	if reloaded, err := h.Queries.GetIssueInWorkspace(r.Context(), db.GetIssueInWorkspaceParams{
		ID:          issue.ID,
		WorkspaceID: issue.WorkspaceID,
	}); err == nil {
		*issue = reloaded
	}
}

func (h *Handler) publishIssueUpdated(r *http.Request, before, updated db.Issue, actorType, actorID string) {
	prefix := h.getIssuePrefix(r.Context(), updated.WorkspaceID)
	resp := issueToResponse(updated, prefix)
	h.fillStatusCategory(r.Context(), updated.WorkspaceID, projectaccess.Hidden{}, &resp)
	h.publish(protocol.EventIssueUpdated, uuidToString(updated.WorkspaceID), actorType, actorID, map[string]any{
		"issue":          resp,
		"status_changed": before.Status != updated.Status,
		"prev_status":    before.Status,
		"creator_type":   updated.CreatorType,
		"creator_id":     uuidToString(updated.CreatorID),
	})
}

func (h *Handler) addSystemComment(r *http.Request, issue db.Issue, content string) {
	created, err := h.Queries.CreateComment(r.Context(), db.CreateCommentParams{
		ID:          dbid.NewV7(),
		IssueID:     issue.ID,
		WorkspaceID: issue.WorkspaceID,
		AuthorType:  "system",
		AuthorID:    pgtype.UUID{Valid: true},
		Content:     content,
		Type:        "system",
	})
	if err != nil {
		slog.Warn("client change scope comment failed", append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		return
	}
	comment := created.Comment()
	h.publish(protocol.EventCommentCreated, uuidToString(issue.WorkspaceID), "system", "", map[string]any{
		"comment":             commentToResponse(comment, nil, nil),
		"issue_title":         issue.Title,
		"issue_assignee_type": textToPtr(issue.AssigneeType),
		"issue_assignee_id":   uuidToPtr(issue.AssigneeID),
		"issue_status":        issue.Status,
		"issue_revision":      created.IssueRevision,
	})
}

func (h *Handler) publishClientChange(r *http.Request, project db.Project, row db.ClientChange, actorType, actorID string) {
	resp := projectToResponse(project)
	h.fillProjectIssueStats(r.Context(), &resp, project)
	resp.ResourceCount = h.loadProjectResourceCount(r.Context(), project.ID)
	h.fillLastAppliedChange(r, &resp, project)
	h.publish(protocol.EventProjectUpdated, uuidToString(project.WorkspaceID), actorType, actorID, map[string]any{
		"project":       resp,
		"client_change": clientChangeToResponse(row),
	})
}
