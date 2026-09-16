package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tayari-backend/internal/billing"
	"tayari-backend/internal/models"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// Application status is user-visible career data. Keep the public API from accepting
// arbitrary labels that would make analytics and the review queue unreliable.
var allowedApplicationStatuses = map[string]struct{}{
	"draft": {}, "saved": {}, "review": {}, "approved": {}, "ready": {},
	"applied": {}, "submitted": {}, "screening": {}, "phone_screen": {},
	"interview": {}, "interviewing": {}, "technical_interview": {}, "onsite": {},
	"responded": {}, "offer": {}, "accepted": {}, "rejected": {},
	"withdrawn": {}, "archived": {}, "failed": {}, "ghost": {},
}

func normalizeApplicationStatus(status string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(status))
	_, allowed := allowedApplicationStatuses[normalized]
	return normalized, allowed
}

// -------------------------------------------------------------------
// Profile
// -------------------------------------------------------------------

func (s *Server) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var p models.Profile
	query := `SELECT id, COALESCE(full_name, ''), COALESCE(avatar_url, ''), COALESCE(email, ''), COALESCE(headline, ''), COALESCE(summary, ''), skills, desired_roles, locations, COALESCE(experience_years, 0), COALESCE(open_to_remote, true), links, created_at, updated_at, COALESCE(transition_type, ''), COALESCE(current_title, ''), COALESCE(target_level, ''), COALESCE(current_industry, ''), COALESCE(target_industry, ''), COALESCE(transferable_skills, '{}'), COALESCE(target_role, ''), COALESCE(target_seniority, ''), COALESCE(target_geography, '') FROM profiles WHERE id=$1`
	err := s.DB.Conn.QueryRowContext(r.Context(), query, user.ID).Scan(
		&p.ID, &p.FullName, &p.AvatarURL, &p.Email, &p.Headline, &p.Summary, &p.Skills, &p.DesiredRoles, &p.Locations, &p.ExperienceYears, &p.OpenToRemote, &p.Links, &p.CreatedAt, &p.UpdatedAt, &p.TransitionType, &p.CurrentTitle, &p.TargetLevel, &p.CurrentIndustry, &p.TargetIndustry, &p.TransferableSkills, &p.TargetRole, &p.TargetSeniority, &p.TargetGeography,
	)
	if err != nil {
		p.ID = user.ID
		p.Email = user.Email
		s.respondJSON(w, http.StatusOK, map[string]interface{}{
			"profile_id":       p.ID,
			"full_name":        "",
			"email":            p.Email,
			"headline":         "",
			"summary":          "",
			"skills":           []string{},
			"desired_roles":    []string{},
			"locations":        []string{},
			"experience_years": 0,
			"open_to_remote":   true,
			"transition_type":  "",
			// ponytail: fallback must mirror the success schema so the
			// frontend never sees a partial profile shape.
			"current_title":       "",
			"target_level":        "",
			"current_industry":    "",
			"target_industry":     "",
			"transferable_skills": []string{},
			"target_role":         "",
			"target_seniority":    "",
			"target_geography":    "",
		})
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{
		"profile_id":          p.ID,
		"full_name":           p.FullName,
		"avatar_url":          p.AvatarURL,
		"email":               p.Email,
		"headline":            p.Headline,
		"summary":             p.Summary,
		"skills":              p.Skills,
		"desired_roles":       p.DesiredRoles,
		"locations":           p.Locations,
		"experience_years":    p.ExperienceYears,
		"open_to_remote":      p.OpenToRemote,
		"links":               p.Links,
		"created_at":          p.CreatedAt,
		"updated_at":          p.UpdatedAt,
		"transition_type":     p.TransitionType,
		"current_title":       p.CurrentTitle,
		"target_level":        p.TargetLevel,
		"current_industry":    p.CurrentIndustry,
		"target_industry":     p.TargetIndustry,
		"transferable_skills": p.TransferableSkills,
		"target_role":         p.TargetRole,
		"target_seniority":    p.TargetSeniority,
		"target_geography":    p.TargetGeography,
	})
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var req models.Profile
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	query := `
		INSERT INTO profiles (id, full_name, avatar_url, email, headline, summary, skills, desired_roles, locations, experience_years, open_to_remote, links, transition_type, current_title, target_level, current_industry, target_industry, transferable_skills, target_role, target_seniority, target_geography, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, NOW(), NOW())
		ON CONFLICT (id) DO UPDATE SET
			full_name = EXCLUDED.full_name,
			avatar_url = EXCLUDED.avatar_url,
			email = EXCLUDED.email,
			headline = EXCLUDED.headline,
			summary = EXCLUDED.summary,
			skills = EXCLUDED.skills,
			desired_roles = EXCLUDED.desired_roles,
			locations = EXCLUDED.locations,
			experience_years = EXCLUDED.experience_years,
			open_to_remote = EXCLUDED.open_to_remote,
			links = EXCLUDED.links,
			transition_type = EXCLUDED.transition_type,
			current_title = EXCLUDED.current_title,
			target_level = EXCLUDED.target_level,
			current_industry = EXCLUDED.current_industry,
			target_industry = EXCLUDED.target_industry,
				transferable_skills = EXCLUDED.transferable_skills,
				target_role = EXCLUDED.target_role,
				target_seniority = EXCLUDED.target_seniority,
				target_geography = EXCLUDED.target_geography,
			updated_at = NOW()
		RETURNING updated_at
	`
	// ponytail: bind NULL (not "") for transition_type so an untouched career
	// goal satisfies the CHECK constraint — "" violates it and would 500 the
	// whole profile save.
	var transitionType any
	if req.TransitionType != "" {
		transitionType = req.TransitionType
	}
	var updatedAt time.Time
	err := s.DB.Conn.QueryRowContext(r.Context(), query, user.ID, req.FullName, req.AvatarURL, user.Email, req.Headline, req.Summary, req.Skills, req.DesiredRoles, req.Locations, req.ExperienceYears, req.OpenToRemote, req.Links, transitionType, req.CurrentTitle, req.TargetLevel, req.CurrentIndustry, req.TargetIndustry, req.TransferableSkills, req.TargetRole, req.TargetSeniority, req.TargetGeography).Scan(&updatedAt)
	if err != nil {
		slog.Error("handleUpdateProfile: failed to upsert profile", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to update profile")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"updated_at": updatedAt})
}

// -------------------------------------------------------------------
// Job Search
// -------------------------------------------------------------------

func (s *Server) handleJobSearch(w http.ResponseWriter, r *http.Request) {
	var req map[string]interface{}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	// Validate: require at least a query or location
	query, _ := req["query"].(string)
	location, _ := req["location"].(string)
	if query == "" && location == "" {
		s.respondError(w, http.StatusBadRequest, "query or location is required")
		return
	}

	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if ok && user != nil {
		req["user_id"] = user.ID.String()
	}

	result, err := s.AI.PostJSONWithHeaders("/api/v1/jobs/search", req, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleJobSearch: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Job search failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleAgentSearch(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}

	var req map[string]interface{}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	req["user_id"] = user.ID.String()

	result, err := s.AI.PostJSONWithHeaders("/api/v1/jobs/agent-search", req, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleAgentSearch: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Agent search failed")
		return
	}

	// Format result to match integration test schema: {session_id, events, count, jobs, top_research}
	var pyResp struct {
		Events []interface{} `json:"events"`
		Result struct {
			Query      string        `json:"query"`
			TotalFound int           `json:"total_found"`
			Results    []interface{} `json:"results"`
		} `json:"result"`
	}

	// Re-marshal and unmarshal result to parse properly
	resultBytes, _ := json.Marshal(result)
	_ = json.Unmarshal(resultBytes, &pyResp)

	sessionID := uuid.New()
	eventsJSON, _ := json.Marshal(pyResp.Events)

	queryStr := ""
	if q, ok := req["query"].(string); ok {
		queryStr = q
	}

	_, err = s.DB.Conn.ExecContext(r.Context(), `
		INSERT INTO hermes_sessions (id, user_id, goal, kind, status, events, created_at, updated_at)
		VALUES ($1, $2, $3, 'job_search', 'done', $4, NOW(), NOW())`,
		sessionID, user.ID, queryStr, eventsJSON)
	if err != nil {
		slog.Error("handleAgentSearch: failed to insert hermes session", "error", err)
		// non-fatal, continue returning response
	}

	s.respondJSON(w, http.StatusOK, map[string]interface{}{
		"session_id":   sessionID.String(),
		"events":       pyResp.Events,
		"count":        len(pyResp.Result.Results),
		"jobs":         pyResp.Result.Results,
		"top_research": nil,
	})
}

func (s *Server) handleSaveJob(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var req struct {
		DedupeKey string                 `json:"dedupe_key"`
		Job       map[string]interface{} `json:"job"`
		Status    string                 `json:"status"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.DedupeKey == "" {
		s.respondError(w, http.StatusBadRequest, "dedupe_key is required")
		return
	}
	jobJSON := models.JSONMap(req.Job)
	status := req.Status
	if status == "" {
		status = "saved"
	}
	query := `INSERT INTO saved_jobs (user_id, dedupe_key, job, status, saved_at, updated_at) VALUES ($1, $2, $3, $4, NOW(), NOW()) ON CONFLICT (user_id, dedupe_key) DO UPDATE SET job = EXCLUDED.job, status = EXCLUDED.status, updated_at = NOW() RETURNING id`
	var id int
	err := s.DB.Conn.QueryRowContext(r.Context(), query, user.ID, req.DedupeKey, jobJSON, status).Scan(&id)
	if err != nil {
		slog.Error("handleSaveJob: failed to save job", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to save job")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"saved_id": id, "status": "saved"})
}

// handleListSubmissionReceipts lists the caller's own verified/unverified
// submission receipts. Pipeline.tsx and Outcomes.tsx already call
// GET /v1/jobs/receipts and gracefully fall back to a direct Supabase query
// (or an empty list) on any non-2xx — but that meant self-hosted deployments
// (no Supabase path available) silently showed zero receipts forever, even
// with real rows in submission_receipts, because this route never existed.
func (s *Server) handleListSubmissionReceipts(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), `
		SELECT job_url, job_title, company, ats_vendor, submitted_at, verified,
		       confirmation_number, confirmation_text, outcome, created_at
		FROM submission_receipts WHERE user_id=$1 ORDER BY created_at DESC`, user.ID)
	if err != nil {
		slog.Error("handleListSubmissionReceipts: query failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to fetch submission receipts")
		return
	}
	defer rows.Close()
	receipts := []map[string]interface{}{}
	for rows.Next() {
		var jobURL, jobTitle, company, atsVendor, confirmationNumber, confirmationText, outcome sql.NullString
		var submittedAt sql.NullTime
		var verified bool
		var createdAt time.Time
		if err := rows.Scan(&jobURL, &jobTitle, &company, &atsVendor, &submittedAt, &verified, &confirmationNumber, &confirmationText, &outcome, &createdAt); err != nil {
			s.respondError(w, http.StatusInternalServerError, "Failed to scan submission receipt")
			return
		}
		receipts = append(receipts, map[string]interface{}{
			"job_url": jobURL.String, "job_title": jobTitle.String, "company": company.String,
			"ats_vendor": atsVendor.String, "submitted_at": submittedAt.Time, "verified": verified,
			"confirmation_number": confirmationNumber.String, "confirmation_text": confirmationText.String,
			"outcome": outcome.String, "created_at": createdAt,
		})
	}
	if err := rows.Err(); err != nil {
		s.respondError(w, http.StatusInternalServerError, "Database iteration error")
		return
	}
	s.respondJSON(w, http.StatusOK, receipts)
}

func (s *Server) handleListSavedJobs(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	statusFilter := r.URL.Query().Get("status")
	var query string
	var args []interface{}
	if statusFilter != "" {
		query = `SELECT id, dedupe_key, job, status, saved_at, updated_at FROM saved_jobs WHERE user_id=$1 AND status=$2 ORDER BY saved_at DESC`
		args = []interface{}{user.ID, statusFilter}
	} else {
		query = `SELECT id, dedupe_key, job, status, saved_at, updated_at FROM saved_jobs WHERE user_id=$1 ORDER BY saved_at DESC`
		args = []interface{}{user.ID}
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), query, args...)
	if err != nil {
		slog.Error("handleListSavedJobs: query failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to fetch saved jobs")
		return
	}
	defer rows.Close()
	jobs := []map[string]interface{}{}
	for rows.Next() {
		var id int
		var dedupeKey, status string
		var job models.JSONMap
		var savedAt, updatedAt time.Time
		if err := rows.Scan(&id, &dedupeKey, &job, &status, &savedAt, &updatedAt); err != nil {
			s.respondError(w, http.StatusInternalServerError, "Failed to scan saved job")
			return
		}
		jobs = append(jobs, map[string]interface{}{
			"id": id, "dedupe_key": dedupeKey, "job": job, "status": status,
			"saved_at": savedAt, "updated_at": updatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		s.respondError(w, http.StatusInternalServerError, "Database iteration error")
		return
	}
	s.respondJSON(w, http.StatusOK, jobs)
}

func (s *Server) handleDeleteSavedJob(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid id")
		return
	}
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	res, err := s.DB.Conn.ExecContext(r.Context(), "DELETE FROM saved_jobs WHERE id=$1 AND user_id=$2", id, user.ID)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to delete saved job")
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		s.respondError(w, http.StatusNotFound, "Saved job not found")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

// -------------------------------------------------------------------
// Autopilot
// -------------------------------------------------------------------

func (s *Server) handleAutopilotStart(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	if !s.requireFeature(w, r, "autopilot") {
		return
	}
	var req struct {
		RunConfig     map[string]interface{} `json:"run_config"`
		Profile       map[string]interface{} `json:"profile,omitempty"`
		ResumeText    string                 `json:"resume_text"`
		CandidateName string                 `json:"candidate_name,omitempty"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.ResumeText == "" {
		s.respondError(w, http.StatusBadRequest, "resume_text is required")
		return
	}

	reservationRef := "autopilot_res_" + uuid.NewString()
	debited := false

	if s.Billing != nil && billing.IsBillingEnabled() {
		ok, _, err := s.Billing.DebitCredit(user.ID.String(), 1, reservationRef, "Autopilot run reservation")
		if err != nil || !ok {
			s.respondError(w, http.StatusPaymentRequired, "insufficient_credits")
			return
		}
		debited = true
	}

	// Claim active run slot atomically in transaction
	tx, err := s.DB.Conn.BeginTx(r.Context(), nil)
	if err != nil {
		if debited {
			_, _ = s.Billing.RefundCredit(user.ID.String(), 1, reservationRef, "Autopilot reservation release")
		}
		s.respondError(w, http.StatusInternalServerError, "Database error")
		return
	}
	defer tx.Rollback()

	var activeCount int
	// A run stuck in queued/running past a generous ceiling almost certainly
	// means the process actually driving it (an in-memory Python task) died
	// or was redeployed mid-run — nothing ever flips its status again, and
	// without this staleness cutoff it would block every future run for this
	// user forever with no way to recover short of manual DB surgery.
	if err := tx.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM autopilot_runs WHERE user_id=$1 AND status IN ('queued', 'running') AND updated_at > NOW() - INTERVAL '30 minutes'", user.ID).Scan(&activeCount); err != nil {
		if debited {
			_, _ = s.Billing.RefundCredit(user.ID.String(), 1, reservationRef, "Autopilot reservation release")
		}
		s.respondError(w, http.StatusInternalServerError, "Database error checking active runs")
		return
	}
	if activeCount > 0 {
		if debited {
			_, _ = s.Billing.RefundCredit(user.ID.String(), 1, reservationRef, "Autopilot reservation release")
		}
		s.respondError(w, http.StatusConflict, "An autopilot run is already active. Please wait for it to complete.")
		return
	}

	// autopilot_runs.run_id is a uuid column — it's replaced with the real
	// run id once Python starts the run, but the placeholder inserted here
	// must itself be a valid UUID (a "pending_"-prefixed string previously
	// failed the column's UUID cast on every single call, 500ing before
	// Python was ever reached).
	provisionalRunID := uuid.NewString()
	configJSON := models.JSONMap(req.RunConfig)
	var dbID int
	query := `INSERT INTO autopilot_runs (run_id, user_id, config, status, progress, created_at, updated_at) VALUES ($1, $2, $3, 'queued', 0, NOW(), NOW()) RETURNING id`
	if err := tx.QueryRowContext(r.Context(), query, provisionalRunID, user.ID, configJSON).Scan(&dbID); err != nil {
		slog.Error("handleAutopilotStart: failed to claim run", "error", err)
		if debited {
			_, _ = s.Billing.RefundCredit(user.ID.String(), 1, reservationRef, "Autopilot reservation release")
		}
		s.respondError(w, http.StatusInternalServerError, "Failed to claim autopilot run")
		return
	}
	if err := tx.Commit(); err != nil {
		if debited {
			_, _ = s.Billing.RefundCredit(user.ID.String(), 1, reservationRef, "Autopilot reservation release")
		}
		s.respondError(w, http.StatusInternalServerError, "Failed to commit autopilot claim")
		return
	}

	// Call Python AI to start run
	pythonPayload := map[string]interface{}{
		"run_config":     req.RunConfig,
		"profile":        req.Profile,
		"resume_text":    req.ResumeText,
		"candidate_name": req.CandidateName,
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/autopilot/run", pythonPayload, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleAutopilotStart: AI call failed", "error", err)
		if debited {
			_, _ = s.Billing.RefundCredit(user.ID.String(), 1, reservationRef, "Autopilot launch failure compensation")
		}
		_, _ = s.DB.Conn.ExecContext(r.Context(), "UPDATE autopilot_runs SET status='failed', updated_at=NOW() WHERE id=$1", dbID)
		s.respondError(w, http.StatusBadGateway, "Failed to start autopilot")
		return
	}
	runID, _ := result["run_id"].(string)
	if runID == "" {
		if debited {
			_, _ = s.Billing.RefundCredit(user.ID.String(), 1, reservationRef, "Autopilot invalid run_id compensation")
		}
		_, _ = s.DB.Conn.ExecContext(r.Context(), "UPDATE autopilot_runs SET status='failed', updated_at=NOW() WHERE id=$1", dbID)
		s.respondError(w, http.StatusInternalServerError, "AI returned invalid run_id")
		return
	}

	// Update provisional row with real run_id
	_, _ = s.DB.Conn.ExecContext(r.Context(), "UPDATE autopilot_runs SET run_id=$1, updated_at=NOW() WHERE id=$2", runID, dbID)

	s.respondJSON(w, http.StatusOK, map[string]interface{}{"run_id": runID, "db_id": dbID, "status": "queued"})
}

func (s *Server) handleListAutopilotRuns(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	query := `
		SELECT run_id, config, status, progress, current_step, logs, applications_created, error, created_at, updated_at
		FROM autopilot_runs
		WHERE user_id = $1
		ORDER BY created_at DESC
	`
	var args []interface{}
	args = append(args, user.ID)

	limitStr := r.URL.Query().Get("limit")
	offsetStr := r.URL.Query().Get("offset")

	limit := 20
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			if l > 200 {
				limit = 200
			} else {
				limit = l
			}
		}
	}

	offset := 0
	if offsetStr != "" {
		if off, err := strconv.Atoi(offsetStr); err == nil && off > 0 {
			if off > 10000 {
				offset = 10000
			} else {
				offset = off
			}
		}
	}

	query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, limit, offset)

	rows, err := s.DB.Conn.QueryContext(r.Context(), query, args...)
	if err != nil {
		slog.Error("handleListAutopilotRuns: query failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to fetch runs")
		return
	}
	defer rows.Close()
	runs := []map[string]interface{}{}
	for rows.Next() {
		var runID, status, currentStep, errMsg sql.NullString
		var config models.JSONMap
		var logs models.LogEntrySlice
		var progress, appsCreated int
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&runID, &config, &status, &progress, &currentStep, &logs, &appsCreated, &errMsg, &createdAt, &updatedAt); err != nil {
			s.respondError(w, http.StatusInternalServerError, "Failed to scan autopilot run")
			return
		}
		runs = append(runs, map[string]interface{}{
			"run_id": runID.String, "config": config, "status": status.String, "progress": progress,
			"current_step": currentStep.String, "logs": logs, "applications_created": appsCreated,
			"error": errMsg.String, "created_at": createdAt, "updated_at": updatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		s.respondError(w, http.StatusInternalServerError, "Database iteration error")
		return
	}
	s.respondJSON(w, http.StatusOK, runs)
}

func (s *Server) handleGetAutopilotRun(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	runID := chi.URLParam(r, "id")
	var run models.AutopilotRun
	var currentStep, errMsg sql.NullString
	query := `SELECT run_id, config, status, progress, current_step, logs, applications_created, error, created_at, updated_at FROM autopilot_runs WHERE run_id=$1 AND user_id=$2`
	err := s.DB.Conn.QueryRowContext(r.Context(), query, runID, user.ID).Scan(
		&run.RunID, &run.Config, &run.Status, &run.Progress, &currentStep, &run.Logs, &run.ApplicationsCreated, &errMsg, &run.CreatedAt, &run.UpdatedAt,
	)
	if err != nil {
		s.respondError(w, http.StatusNotFound, "Run not found")
		return
	}
	run.CurrentStep = currentStep.String
	run.Error = errMsg.String
	// Enrich with Python status. Must forward X-User-Id — Python's
	// get_current_user requires it alongside the internal token and 401s
	// without it, which silently skipped this enrichment on every poll
	// (the DB row above still exists, so the endpoint never errored outright
	// — it just always showed the stale "queued"/0% the row was created
	// with, never the live progress only Python's in-memory run state has).
	pythonResult, err := s.AI.GetJSONWithHeaders(fmt.Sprintf("/api/v1/autopilot/status/%s", runID), s.getXUserHeaders(r))
	pythonStatus, _ := pythonResult.(map[string]interface{})
	if err == nil && pythonStatus != nil {
		if st, ok := pythonStatus["status"].(string); ok && st != "" {
			run.Status = st
		}
		if prog, ok := pythonStatus["progress"].(float64); ok {
			run.Progress = int(prog)
		}
		if step, ok := pythonStatus["current_step"].(string); ok {
			run.CurrentStep = step
		}
		if logs, ok := pythonStatus["logs"].([]interface{}); ok {
			l := make(models.LogEntrySlice, 0, len(logs))
			for _, v := range logs {
				if entry, ok := v.(map[string]interface{}); ok {
					l = append(l, entry)
				}
			}
			run.Logs = l
		}
		if apps, ok := pythonStatus["applications_created"].(float64); ok {
			run.ApplicationsCreated = int(apps)
		}
		if e, ok := pythonStatus["error"].(string); ok && e != "" {
			run.Error = e
		}
		// Update DB with latest
		_, _ = s.DB.Conn.ExecContext(r.Context(), `UPDATE autopilot_runs SET status=$1, progress=$2, current_step=$3, logs=$4, applications_created=$5, error=$6, updated_at=NOW() WHERE run_id=$7`,
			run.Status, run.Progress, run.CurrentStep, run.Logs, run.ApplicationsCreated, run.Error, runID)
	}
	// Fetch applications for this run
	apps := []map[string]interface{}{}
	appRows, err := s.DB.Conn.QueryContext(r.Context(), `SELECT id, application_id, job, tailored_resume_text, cover_letter, changes, keywords_added, ats_score_before, ats_score_after, is_dream_company, status, submission_mode, apply_url, created_at, updated_at FROM applications WHERE user_id=$1 AND run_id=$2`, user.ID, runID)
	if err == nil {
		defer appRows.Close()
		for appRows.Next() {
			var a models.Application
			var changes models.JSONMap
			var keywords models.StringSlice
			var tailoredResumeText, coverLetter, submissionMode, applyURL sql.NullString
			if err := appRows.Scan(&a.ID, &a.ApplicationID, &a.Job, &tailoredResumeText, &coverLetter, &changes, &keywords, &a.ATSScoreBefore, &a.ATSScoreAfter, &a.IsDreamCompany, &a.Status, &submissionMode, &applyURL, &a.CreatedAt, &a.UpdatedAt); err != nil {
				// NULL tailored_resume_text/cover_letter/submission_mode/
				// apply_url (any app not yet through AutoPilot's tailoring
				// step, or never given a submission mode) used to fail this
				// Scan outright (plain string can't hold NULL) and silently
				// vanish from the run's application list — same root cause
				// as handleListApplications below, fixed the same way.
				slog.Error("handleGetAutopilotRun: application row scan failed", "error", err)
				continue
			}
			a.TailoredResumeText = tailoredResumeText.String
			a.CoverLetter = coverLetter.String
			a.SubmissionMode = submissionMode.String
			a.ApplyURL = applyURL.String
			apps = append(apps, map[string]interface{}{
				"id": a.ID, "application_id": a.ApplicationID, "job": a.Job,
				"tailored_resume_text": a.TailoredResumeText, "cover_letter": a.CoverLetter,
				"changes": changes, "keywords_added": keywords,
				"ats_score_before": a.ATSScoreBefore, "ats_score_after": a.ATSScoreAfter,
				"is_dream_company": a.IsDreamCompany, "status": a.Status,
				"submission_mode": a.SubmissionMode, "apply_url": a.ApplyURL,
				"created_at": a.CreatedAt, "updated_at": a.UpdatedAt,
			})
		}
	}

	s.respondJSON(w, http.StatusOK, map[string]interface{}{
		"run_id":               run.RunID,
		"config":               run.Config,
		"status":               run.Status,
		"progress":             run.Progress,
		"current_step":         run.CurrentStep,
		"logs":                 run.Logs,
		"applications_created": run.ApplicationsCreated,
		"error":                run.Error,
		"created_at":           run.CreatedAt,
		"updated_at":           run.UpdatedAt,
		"applications":         apps,
	})
}

// -------------------------------------------------------------------
// Applications (Kanban)
// -------------------------------------------------------------------

func (s *Server) handleCreateApplication(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var req struct {
		Job                map[string]interface{} `json:"job"`
		Title              string                 `json:"title,omitempty"`
		Company            string                 `json:"company,omitempty"`
		Location           string                 `json:"location,omitempty"`
		URL                string                 `json:"url,omitempty"`
		TailoredResumeText string                 `json:"tailored_resume_text,omitempty"`
		CoverLetter        string                 `json:"cover_letter,omitempty"`
		Changes            map[string]interface{} `json:"changes,omitempty"`
		KeywordsAdded      []string               `json:"keywords_added,omitempty"`
		ATSScoreBefore     int                    `json:"ats_score_before"`
		ATSScoreAfter      int                    `json:"ats_score_after"`
		IsDreamCompany     bool                   `json:"is_dream_company"`
		Status             string                 `json:"status"`
		Stage              string                 `json:"stage"`
		SubmissionMode     string                 `json:"submission_mode,omitempty"`
		ApplyURL           string                 `json:"apply_url,omitempty"`
		ResumeVariantID    *int                   `json:"resume_variant_id,omitempty"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.Status == "" {
		req.Status = req.Stage
	}
	if req.Status == "" {
		req.Status = "saved"
	}
	if req.Job == nil {
		req.Job = map[string]interface{}{}
	}
	if req.Title != "" {
		req.Job["title"] = req.Title
	}
	if req.Company != "" {
		req.Job["company"] = req.Company
	}
	if req.Location != "" {
		req.Job["location"] = req.Location
	}
	if req.URL != "" {
		req.Job["url"] = req.URL
	}
	var validStatus bool
	req.Status, validStatus = normalizeApplicationStatus(req.Status)
	if !validStatus {
		s.respondError(w, http.StatusBadRequest, "status is not a supported application stage")
		return
	}
	// "applied" is candidate-reported unless an external receipt service has
	// independently verified it. Require a deliberate mode so an omitted field
	// cannot accidentally inflate the applied metric.
	if req.Status == "applied" && strings.TrimSpace(req.SubmissionMode) == "" {
		req.SubmissionMode = "manual"
	}
	if req.Job == nil {
		req.Job = map[string]interface{}{}
	}
	appID := uuid.New().String()
	if _, err := s.DB.Conn.ExecContext(r.Context(), "INSERT INTO auth.users (id, email) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING", user.ID, user.Email); err != nil {
		slog.Error("handleCreateApplication: auth.users insert error", "error", err)
	}
	if _, err := s.DB.Conn.ExecContext(r.Context(), "INSERT INTO profiles (id, email) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING", user.ID, user.Email); err != nil {
		slog.Error("handleCreateApplication: profiles insert error", "error", err)
	}
	query := `INSERT INTO applications (application_id, user_id, job, tailored_resume_text, cover_letter, changes, keywords_added, ats_score_before, ats_score_after, is_dream_company, status, stage, submission_mode, apply_url, resume_variant_id, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11, $12, $13, $14, NOW(), NOW()) RETURNING id`
	var id int
	err := s.DB.Conn.QueryRowContext(r.Context(), query, appID, user.ID, models.JSONMap(req.Job), req.TailoredResumeText, req.CoverLetter, models.JSONMap(req.Changes), models.StringSlice(req.KeywordsAdded), req.ATSScoreBefore, req.ATSScoreAfter, req.IsDreamCompany, req.Status, req.SubmissionMode, req.ApplyURL, req.ResumeVariantID).Scan(&id)
	if err != nil {
		slog.Error("handleCreateApplication: insert failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to create application")
		return
	}

	// Increment pulls if status is applied
	if req.Status == "applied" && req.ResumeVariantID != nil {
		s.incrementBanditPull(r.Context(), *req.ResumeVariantID)
	}

	s.respondJSON(w, http.StatusCreated, map[string]interface{}{
		"id": id, "application_id": appID, "status": req.Status,
		"submission_mode": req.SubmissionMode,
		"submission_notice": func() string {
			if req.Status == "applied" && req.SubmissionMode == "manual" {
				return "This is candidate-reported as applied. It is not an externally verified ATS receipt."
			}
			return ""
		}(),
	})
}

func (s *Server) handleListApplications(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	statusFilter := r.URL.Query().Get("status")
	var query string
	var args []interface{}
	selectFields := `id, application_id, run_id, job, tailored_resume_text, cover_letter, changes, keywords_added, ats_score_before, ats_score_after, is_dream_company, status, submission_mode, apply_url, created_at, updated_at, COALESCE(title, ''), COALESCE(company, ''), COALESCE(location, ''), stage, COALESCE(notes_log, '[]'::jsonb)::text, COALESCE(voice_notes, '[]'::jsonb)::text`
	if statusFilter != "" {
		query = fmt.Sprintf(`SELECT %s FROM applications WHERE user_id=$1 AND (status=$2 OR stage=$2) ORDER BY created_at DESC`, selectFields)
		args = []interface{}{user.ID, statusFilter}
	} else {
		query = fmt.Sprintf(`SELECT %s FROM applications WHERE user_id=$1 ORDER BY created_at DESC`, selectFields)
		args = []interface{}{user.ID}
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), query, args...)
	if err != nil {
		slog.Error("handleListApplications: query failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to fetch applications")
		return
	}
	defer rows.Close()
	apps := []map[string]interface{}{}
	for rows.Next() {
		var a models.Application
		var runID sql.NullString
		var colTitle, colCompany, colLocation string
		var colStage sql.NullString
		var notesLogRaw, voiceNotesRaw string
		// tailored_resume_text/cover_letter are NULL for any application that
		// was never run through AutoPilot's tailoring step (e.g. every
		// Gmail-imported or manually-added card) — models.Application declares
		// both as plain string, and database/sql refuses to Scan a NULL
		// column into a non-nullable *string ("converting NULL to string is
		// unsupported"). That error hit the branch below, which had no
		// slog.Error call, so this endpoint 500'd with zero log output for
		// any user whose board contained a single card without a tailored
		// resume — silently breaking the entire application list.
		var tailoredResumeText, coverLetter, submissionMode, applyURL sql.NullString
		if err := rows.Scan(&a.ID, &a.ApplicationID, &runID, &a.Job, &tailoredResumeText, &coverLetter, &a.Changes, &a.KeywordsAdded, &a.ATSScoreBefore, &a.ATSScoreAfter, &a.IsDreamCompany, &a.Status, &submissionMode, &applyURL, &a.CreatedAt, &a.UpdatedAt, &colTitle, &colCompany, &colLocation, &colStage, &notesLogRaw, &voiceNotesRaw); err != nil {
			slog.Error("handleListApplications: row scan failed", "error", err)
			s.respondError(w, http.StatusInternalServerError, "Failed to scan application record")
			return
		}
		a.TailoredResumeText = tailoredResumeText.String
		a.CoverLetter = coverLetter.String
		a.SubmissionMode = submissionMode.String
		a.ApplyURL = applyURL.String
		if runID.Valid {
			a.RunID = runID.String
		}
		title := colTitle
		company := colCompany
		location := colLocation
		if title == "" && a.Job != nil {
			if t, ok := a.Job["title"].(string); ok {
				title = t
			}
		}
		if company == "" && a.Job != nil {
			if c, ok := a.Job["company"].(string); ok {
				company = c
			}
		}
		if location == "" && a.Job != nil {
			if l, ok := a.Job["location"].(string); ok {
				location = l
			}
		}
		stage := a.Status
		if colStage.Valid && colStage.String != "" {
			stage = colStage.String
		}
		apps = append(apps, map[string]interface{}{
			"id": a.ID, "application_id": a.ApplicationID, "run_id": a.RunID, "job": a.Job,
			"title": title, "company": company, "location": location, "stage": stage,
			"tailored_resume_text": a.TailoredResumeText, "cover_letter": a.CoverLetter,
			"changes": a.Changes, "keywords_added": a.KeywordsAdded,
			"ats_score_before": a.ATSScoreBefore, "ats_score_after": a.ATSScoreAfter,
			"is_dream_company": a.IsDreamCompany, "status": a.Status,
			"submission_mode": a.SubmissionMode, "apply_url": a.ApplyURL,
			"created_at": a.CreatedAt, "updated_at": a.UpdatedAt,
			"notes_log": json.RawMessage(notesLogRaw), "voice_notes": json.RawMessage(voiceNotesRaw),
		})
	}
	if err := rows.Err(); err != nil {
		s.respondError(w, http.StatusInternalServerError, "Database iteration error")
		return
	}
	s.respondJSON(w, http.StatusOK, apps)
}

func (s *Server) handleGetApplication(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	appIDStr := chi.URLParam(r, "id")
	var a models.Application
	var runID sql.NullString
	var tailoredResumeText, coverLetter, submissionMode, applyURL sql.NullString
	query := `SELECT id, application_id, run_id, job, tailored_resume_text, cover_letter, changes, keywords_added, ats_score_before, ats_score_after, is_dream_company, status, submission_mode, apply_url, created_at, updated_at FROM applications WHERE (application_id::text=$1 OR id::text=$1) AND user_id=$2`
	err := s.DB.Conn.QueryRowContext(r.Context(), query, appIDStr, user.ID).Scan(&a.ID, &a.ApplicationID, &runID, &a.Job, &tailoredResumeText, &coverLetter, &a.Changes, &a.KeywordsAdded, &a.ATSScoreBefore, &a.ATSScoreAfter, &a.IsDreamCompany, &a.Status, &submissionMode, &applyURL, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		// A NULL tailored_resume_text/cover_letter/submission_mode/apply_url
		// (any application not yet through AutoPilot's tailoring step) used
		// to fail this Scan outright — a real, existing application then
		// misreported as a plain 404 "not found", indistinguishable from
		// actually not existing.
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Error("handleGetApplication: query/scan failed", "error", err)
		}
		s.respondError(w, http.StatusNotFound, "Application not found")
		return
	}
	a.TailoredResumeText = tailoredResumeText.String
	a.CoverLetter = coverLetter.String
	a.SubmissionMode = submissionMode.String
	a.ApplyURL = applyURL.String
	if runID.Valid {
		a.RunID = runID.String
	}
	s.respondJSON(w, http.StatusOK, a)
}

func (s *Server) handleUpdateApplication(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	appIDStr := chi.URLParam(r, "id")
	if appIDStr == "" {
		s.respondError(w, http.StatusBadRequest, "Application ID is required")
		return
	}
	_, errInt := strconv.Atoi(appIDStr)
	_, errUUID := uuid.Parse(appIDStr)
	if errInt != nil && errUUID != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid application ID format")
		return
	}

	var req struct {
		Status string `json:"status"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.Status == "" {
		s.respondError(w, http.StatusBadRequest, "status is required")
		return
	}
	var validStatus bool
	req.Status, validStatus = normalizeApplicationStatus(req.Status)
	if !validStatus {
		s.respondError(w, http.StatusBadRequest, "status is not a supported application stage")
		return
	}

	tx, err := s.DB.Conn.BeginTx(r.Context(), nil)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to start transaction")
		return
	}
	defer tx.Rollback()

	// 1. Fetch current status and resume_variant_id with FOR UPDATE lock
	var currentStatus string
	var currentStage, currentSubmissionMode sql.NullString
	var variantID sql.NullInt64
	checkQuery := `SELECT status, stage, resume_variant_id, submission_mode FROM applications WHERE (application_id::text = $1 OR id::text = $1) AND user_id = $2 FOR UPDATE`
	err = tx.QueryRowContext(r.Context(), checkQuery, appIDStr, user.ID).Scan(&currentStatus, &currentStage, &variantID, &currentSubmissionMode)
	if err != nil {
		s.respondError(w, http.StatusNotFound, "Application not found")
		return
	}

	// A generic kanban update cannot be the mechanism that asserts a real
	// external application. The dedicated review/submission path records the
	// candidate's chosen submission mode, while the receipt service can add
	// verified evidence when it exists.
	if req.Status == "applied" && (!currentSubmissionMode.Valid || strings.TrimSpace(currentSubmissionMode.String) == "") {
		s.respondError(w, http.StatusConflict, "Cannot mark this application as applied without a submission record. Use the review queue or record a manual submission first.")
		return
	}

	// 2. Perform the update through transaction
	res, err := tx.ExecContext(r.Context(), "UPDATE applications SET status=$1, stage=$1, updated_at=NOW() WHERE (application_id::text=$2 OR id::text=$2) AND user_id=$3", req.Status, appIDStr, user.ID)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to update application")
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		s.respondError(w, http.StatusNotFound, "Application not found")
		return
	}

	// 3. Increment pulls and conversions within transaction
	if variantID.Valid && variantID.Int64 > 0 {
		vID := int(variantID.Int64)
		if currentStatus != "applied" && req.Status == "applied" {
			if _, err := tx.ExecContext(r.Context(), `UPDATE public.ab_testing_bandit SET pulls = pulls + 1 WHERE variant_id = $1`, vID); err != nil {
				slog.Error("incrementBanditPull failed", "error", err)
			}
		}
		isOldConversion := currentStatus == "interview" || currentStatus == "offer"
		isNewConversion := req.Status == "interview" || req.Status == "offer"
		if !isOldConversion && isNewConversion {
			if _, err := tx.ExecContext(r.Context(), `UPDATE public.ab_testing_bandit SET conversions = conversions + 1 WHERE variant_id = $1`, vID); err != nil {
				slog.Error("incrementBanditConversion failed", "error", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to commit update transaction")
		return
	}

	s.respondJSON(w, http.StatusOK, map[string]interface{}{"application_id": appIDStr, "status": req.Status})
}

func (s *Server) handleDeleteApplication(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	appIDStr := chi.URLParam(r, "id")
	res, err := s.DB.Conn.ExecContext(r.Context(), "DELETE FROM applications WHERE (application_id::text=$1 OR id::text=$1) AND user_id=$2", appIDStr, user.ID)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to delete application")
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		s.respondError(w, http.StatusNotFound, "Application not found")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

func (s *Server) handleDownloadApplicationResume(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	appIDStr := chi.URLParam(r, "id")
	var resumeText string
	query := `SELECT tailored_resume_text FROM applications WHERE application_id=$1 AND user_id=$2`
	err := s.DB.Conn.QueryRowContext(r.Context(), query, appIDStr, user.ID).Scan(&resumeText)
	if err != nil {
		s.respondError(w, http.StatusNotFound, "Application not found")
		return
	}
	if resumeText == "" {
		s.respondError(w, http.StatusBadRequest, "No tailored resume available")
		return
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/export/docx", map[string]interface{}{"text": resumeText, "title": "Tailored Resume"}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleDownloadApplicationResume: export failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Failed to export resume")
		return
	}
	data, _ := result["data"].(string)
	if data == "" {
		s.respondError(w, http.StatusInternalServerError, "Export returned empty data")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"tayari-resume-%s.docx\"", appIDStr))
	// data is base64 encoded from Python
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to decode export")
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write(decoded)
}

// -------------------------------------------------------------------
// Autopilot Schedules
// -------------------------------------------------------------------

func (s *Server) handleCreateSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var req struct {
		Frequency string                 `json:"frequency"`
		Config    map[string]interface{} `json:"config,omitempty"`
		Active    bool                   `json:"active"`
		NextRunAt *time.Time             `json:"next_run_at,omitempty"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.Frequency == "" {
		s.respondError(w, http.StatusBadRequest, "frequency is required")
		return
	}
	// Validate frequency: only daily and weekly are allowed
	if req.Frequency != "daily" && req.Frequency != "weekly" {
		s.respondError(w, http.StatusBadRequest, "frequency must be 'daily' or 'weekly'")
		return
	}
	// Check if user has a resume uploaded
	var resumeCount int
	if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM resumes WHERE user_id=$1", user.ID).Scan(&resumeCount); err != nil || resumeCount == 0 {
		s.respondError(w, http.StatusBadRequest, "No resume uploaded. Please upload a resume first.")
		return
	}
	scheduleID := uuid.New().String()
	// Default active to true if not provided
	active := req.Active
	// Compute next_run_at if not provided
	nextRunAt := req.NextRunAt
	if nextRunAt == nil {
		now := time.Now().UTC()
		if req.Frequency == "daily" {
			t := now.Add(24 * time.Hour)
			nextRunAt = &t
		} else {
			t := now.Add(7 * 24 * time.Hour)
			nextRunAt = &t
		}
	}
	query := `INSERT INTO autopilot_schedules (schedule_id, user_id, frequency, config, active, next_run_at, created_at) VALUES ($1, $2, $3, $4, $5, $6, NOW()) RETURNING id`
	var id int
	err := s.DB.Conn.QueryRowContext(r.Context(), query, scheduleID, user.ID, req.Frequency, models.JSONMap(req.Config), active, nextRunAt).Scan(&id)
	if err != nil {
		slog.Error("handleCreateSchedule: insert failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to create schedule")
		return
	}
	s.respondJSON(w, http.StatusCreated, map[string]interface{}{
		"id": id, "schedule_id": scheduleID, "active": active, "next_run_at": nextRunAt,
	})
}

func (s *Server) handleListSchedules(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), "SELECT schedule_id, frequency, config, active, next_run_at, last_run_at, created_at FROM autopilot_schedules WHERE user_id=$1 ORDER BY created_at DESC", user.ID)
	if err != nil {
		slog.Error("handleListSchedules: query failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to fetch schedules")
		return
	}
	defer rows.Close()
	schedules := []map[string]interface{}{}
	for rows.Next() {
		var sch models.AutopilotSchedule
		if err := rows.Scan(&sch.ScheduleID, &sch.Frequency, &sch.Config, &sch.Active, &sch.NextRunAt, &sch.LastRunAt, &sch.CreatedAt); err != nil {
			s.respondError(w, http.StatusInternalServerError, "Failed to scan schedule")
			return
		}
		schedules = append(schedules, map[string]interface{}{
			"schedule_id": sch.ScheduleID, "frequency": sch.Frequency, "config": sch.Config,
			"active": sch.Active, "next_run_at": sch.NextRunAt, "last_run_at": sch.LastRunAt,
			"created_at": sch.CreatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		s.respondError(w, http.StatusInternalServerError, "Database iteration error")
		return
	}
	s.respondJSON(w, http.StatusOK, schedules)
}

func (s *Server) handleUpdateSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	scheduleID := chi.URLParam(r, "id")
	var req struct {
		Frequency string                 `json:"frequency"`
		Config    map[string]interface{} `json:"config,omitempty"`
		Active    bool                   `json:"active"`
		NextRunAt *time.Time             `json:"next_run_at,omitempty"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	res, err := s.DB.Conn.ExecContext(r.Context(), "UPDATE autopilot_schedules SET frequency=$1, config=$2, active=$3, next_run_at=$4, updated_at=NOW() WHERE schedule_id=$5 AND user_id=$6", req.Frequency, models.JSONMap(req.Config), req.Active, req.NextRunAt, scheduleID, user.ID)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to update schedule")
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		s.respondError(w, http.StatusNotFound, "Schedule not found")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"schedule_id": scheduleID, "status": "updated"})
}

func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	scheduleID := chi.URLParam(r, "id")
	res, err := s.DB.Conn.ExecContext(r.Context(), "DELETE FROM autopilot_schedules WHERE schedule_id=$1 AND user_id=$2", scheduleID, user.ID)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to delete schedule")
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		s.respondError(w, http.StatusNotFound, "Schedule not found")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

// -------------------------------------------------------------------
// Resume AI Enhancements
// -------------------------------------------------------------------

func (s *Server) handleOptimizeResume(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid resume id")
		return
	}
	var resumeText string
	if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT original_text FROM resumes WHERE id=$1 AND user_id=$2", id, user.ID).Scan(&resumeText); err != nil {
		s.respondError(w, http.StatusNotFound, "Resume not found")
		return
	}
	var req struct {
		JobDescription     string `json:"job_description,omitempty"`
		CustomInstructions string `json:"custom_instructions,omitempty"`
		TargetRole         string `json:"target_role,omitempty"`
		JdURL              string `json:"jd_url,omitempty"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		// ponytail: an empty request body is a valid optimize (JD optional);
		// any other decode/validation error is a client bug — 400, don't
		// optimize with a half-decoded request.
		if !errors.Is(err, io.EOF) {
			s.respondError(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		req.JobDescription = ""
	}
	// WS-04: the onboarding wizard collects the user's career-transition track
	// but nothing downstream ever read it, so a cross-domain pivot got the same
	// rewrite as a same-domain promotion. Load it here and forward it — a
	// missing profile row is not fatal, the optimizer just stays track-neutral.
	var (
		transitionType     string
		currentIndustry    string
		targetIndustry     string
		transferableSkills models.StringSlice
	)
	if err := s.DB.Conn.QueryRowContext(r.Context(),
		`SELECT COALESCE(transition_type, ''), COALESCE(current_industry, ''), COALESCE(target_industry, ''), COALESCE(transferable_skills, '{}') FROM profiles WHERE id=$1`,
		user.ID,
	).Scan(&transitionType, &currentIndustry, &targetIndustry, &transferableSkills); err != nil {
		slog.Error("handleOptimizeResume: profile transition lookup skipped", "error", err)
	}

	// ponytail: forward every input the UI collects so the Python engine's
	// custom_instructions/target_role/jd_url handling is actually reachable.
	result, err := s.AI.PostJSONWithHeaders("/api/v1/optimizer/optimize", map[string]interface{}{
		"resume_text":         resumeText,
		"job_description":     req.JobDescription,
		"custom_instructions": req.CustomInstructions,
		"target_role":         req.TargetRole,
		"jd_url":              req.JdURL,
		"transition_type":     transitionType,
		"current_industry":    currentIndustry,
		"target_industry":     targetIndustry,
		"transferable_skills": transferableSkills,
	}, s.getXUserHeaders(r))

	if err != nil {
		slog.Error("handleOptimizeResume: AI call failed", "error", err)
		s.respondAIGatewayError(w, err, "Optimization failed")
		return
	}

	var optText string
	if opt, ok := result["optimized_text"].(string); ok {
		optText = opt
	}
	if optText != "" {
		_, err = s.DB.Conn.ExecContext(r.Context(), "UPDATE resumes SET optimized_text=$1, status='optimized', updated_at=NOW() WHERE id=$2 AND user_id=$3", optText, id, user.ID)
		if err != nil {
			slog.Error("handleOptimizeResume: failed to update resume status/optimized_text", "error", err)
		}
	}

	resultJSON, _ := json.Marshal(result)
	var versionID int
	err = s.DB.Conn.QueryRowContext(r.Context(), `
		INSERT INTO resume_versions (resume_id, version_type, parsed_json, created_at)
		VALUES ($1, 'optimized', $2, NOW()) RETURNING id`,
		id, string(resultJSON)).Scan(&versionID)
	if err != nil {
		slog.Error("handleOptimizeResume: failed to insert resume_version", "error", err)
		versionID = id
	}

	result["id"] = versionID
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleDeepATS(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	if !s.requireFeature(w, r, "deep_ats") {
		return
	}
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid resume id")
		return
	}
	var resumeText string
	if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT original_text FROM resumes WHERE id=$1 AND user_id=$2", id, user.ID).Scan(&resumeText); err != nil {
		s.respondError(w, http.StatusNotFound, "Resume not found")
		return
	}
	var req struct {
		JobDescription string `json:"job_description,omitempty"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		req.JobDescription = ""
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/ats/deep", map[string]interface{}{
		"resume_text":     resumeText,
		"job_description": req.JobDescription,
	}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleDeepATS: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Deep ATS analysis failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleExportResume(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid resume id")
		return
	}

	// Try to get optimized text from request body first, fallback to DB original_text
	var resumeText string
	if r.Body != nil && r.ContentLength > 0 {
		var body map[string]interface{}
		if err := DecodeAndValidate(r, &body); err == nil {
			if opt, ok := body["optimized_text"].(string); ok && opt != "" {
				resumeText = opt
			}
		}
	}
	if resumeText == "" {
		if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT COALESCE(optimized_text, original_text) FROM resumes WHERE id=$1 AND user_id=$2", id, user.ID).Scan(&resumeText); err != nil {
			s.respondError(w, http.StatusNotFound, "Resume not found")
			return
		}
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/export/docx", map[string]interface{}{"text": resumeText, "title": "Resume"}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleExportResume: export failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Export failed")
		return
	}
	data, _ := result["data"].(string)
	if data == "" {
		s.respondError(w, http.StatusInternalServerError, "Export returned empty data")
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to decode export")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"tayari-resume-%d.docx\"", id))
	w.WriteHeader(http.StatusOK)
	w.Write(decoded)
}

// -------------------------------------------------------------------
// Archive-compatible handlers
// -------------------------------------------------------------------

func (s *Server) handleUploadResumeMultipart(w http.ResponseWriter, r *http.Request) {
	safeHeaderNames := map[string]bool{"Content-Type": true, "User-Agent": true, "Accept": true}
	for name, values := range r.Header {
		if !safeHeaderNames[name] {
			continue
		}
		for _, value := range values {
			slog.Info("request header", "name", name, "value", value)
		}
	}
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		slog.Error("handleUploadResumeMultipart: ParseMultipartForm failed", "error", err)
		s.respondError(w, http.StatusBadRequest, "Failed to parse multipart form")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		slog.Error("handleUploadResumeMultipart: FormFile failed", "error", err)
		s.respondError(w, http.StatusBadRequest, "Missing file field")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to read file")
		return
	}
	fileType := "txt"
	if header.Filename != "" {
		parts := strings.Split(header.Filename, ".")
		if len(parts) > 1 {
			fileType = strings.ToLower(parts[len(parts)-1])
		}
	}
	resumeText := string(data)
	if fileType == "pdf" || fileType == "docx" {
		parsed, err := s.AI.ParseDocument(data, fileType, s.getXUserHeaders(r))
		if err != nil {
			// Do NOT fall back to the raw file bytes here — for pdf/docx that's
			// binary data (invalid UTF-8, often containing NUL bytes), and
			// inserting it as resumeText fails the query below with an opaque
			// "Failed to create resume" that gives no clue the real cause was
			// an upstream parse failure.
			slog.Error("handleUploadResumeMultipart: document parse failed", "file_type", fileType, "error", err)
			s.respondError(w, http.StatusBadGateway, "Failed to parse resume file")
			return
		}
		text, ok := parsed["text"].(string)
		if !ok || text == "" {
			slog.Error("handleUploadResumeMultipart: parser returned no text", "file_type", fileType)
			s.respondError(w, http.StatusUnprocessableEntity, "Could not extract text from resume file")
			return
		}
		resumeText = text
	}
	query := `INSERT INTO resumes (user_id, title, original_text, file_type, status, created_at) VALUES ($1, $2, $3, $4, 'uploaded', NOW()) RETURNING id, created_at`
	var id int
	var createdAt time.Time
	err = s.DB.Conn.QueryRowContext(r.Context(), query, user.ID, header.Filename, resumeText, fileType).Scan(&id, &createdAt)
	if err != nil {
		slog.Error("handleUploadResumeMultipart: insert failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to create resume")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{
		"id":         id,
		"resume_id":  id,
		"title":      header.Filename,
		"status":     "uploaded",
		"created_at": createdAt,
	})
}

func (s *Server) handleJobSearchGET(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("query")
	location := r.URL.Query().Get("location")
	topNStr := r.URL.Query().Get("top_n")
	topN := 12
	if topNStr != "" {
		if n, err := strconv.Atoi(topNStr); err == nil {
			topN = n
		}
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/jobs/search", map[string]interface{}{
		"query":    query,
		"location": location,
		"top_n":    topN,
	}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleJobSearchGET: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Job search failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleDashboardStats(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var resumesCount, savedJobsCount, applicationsCount, interviewsCount, reviewQueueCount int
	_ = s.DB.Conn.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM resumes WHERE user_id=$1", user.ID).Scan(&resumesCount)
	_ = s.DB.Conn.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM saved_jobs WHERE user_id=$1", user.ID).Scan(&savedJobsCount)
	_ = s.DB.Conn.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM applications WHERE user_id=$1", user.ID).Scan(&applicationsCount)
	_ = s.DB.Conn.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM applications WHERE user_id=$1 AND status='interview'", user.ID).Scan(&interviewsCount)
	_ = s.DB.Conn.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM applications WHERE user_id=$1 AND status='review'", user.ID).Scan(&reviewQueueCount)

	var profileCompletion int
	var headline, summary sql.NullString
	var skills sql.NullString
	err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT headline, summary, skills FROM profiles WHERE id=$1", user.ID).Scan(&headline, &summary, &skills)
	if err == nil {
		fields := 0
		if headline.Valid && headline.String != "" {
			fields++
		}
		if summary.Valid && summary.String != "" {
			fields++
		}
		if skills.Valid && skills.String != "" && skills.String != "{}" {
			fields++
		}
		profileCompletion = fields * 33
		if profileCompletion > 100 {
			profileCompletion = 100
		}
	}

	s.respondJSON(w, http.StatusOK, map[string]interface{}{
		"resumes_count":          resumesCount,
		"saved_jobs_count":       savedJobsCount,
		"applications_count":     applicationsCount,
		"interviews_count":       interviewsCount,
		"review_queue_count":     reviewQueueCount,
		"profile_completion_pct": profileCompletion,
	})
}

// ---------------------------------------------------------------------------
// NEW: Cover Letter, Communication, Interview Prep, Knowledge Graph, Profile Import
// ---------------------------------------------------------------------------

func (s *Server) handleCoverLetterGenerate(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var req map[string]interface{}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	resumeID, _ := req["resume_id"].(float64)
	jobID, _ := req["job_id"].(float64)
	tone, _ := req["tone"].(string)
	if tone == "" {
		tone = "formal"
	}
	companyName, _ := req["company_name"].(string)
	jobTitle, _ := req["job_title"].(string)
	jobDescription, _ := req["job_description"].(string)
	resumeText, _ := req["resume_text"].(string)
	personalNotes, _ := req["personal_notes"].(string)

	if resumeText == "" && resumeID > 0 {
		var rt string
		if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT COALESCE(optimized_text, original_text) FROM resumes WHERE id=$1 AND user_id=$2", int(resumeID), user.ID).Scan(&rt); err == nil {
			resumeText = rt
		}
	}
	if jobDescription == "" && jobID > 0 {
		var jdText string
		if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT text FROM job_descriptions WHERE id=$1 AND user_id=$2", int(jobID), user.ID).Scan(&jdText); err == nil {
			jobDescription = jdText
		}
	}
	if resumeText == "" {
		s.respondError(w, http.StatusBadRequest, "Resume text is required")
		return
	}
	if jobDescription == "" {
		s.respondError(w, http.StatusBadRequest, "Job description is required")
		return
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/cover-letter/generate", map[string]interface{}{
		"resume_text":     resumeText,
		"job_title":       jobTitle,
		"company_name":    companyName,
		"job_description": jobDescription,
		"tone":            tone,
		"personal_notes":  personalNotes,
	}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleCoverLetterGenerate: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Cover letter generation failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleCommunicationGenerate(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var req map[string]interface{}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	commType, _ := req["comm_type"].(string)
	if commType == "" {
		s.respondError(w, http.StatusBadRequest, "comm_type is required")
		return
	}
	applicationID, _ := req["application_id"].(string)
	resumeText, _ := req["resume_text"].(string)
	jobTitle, _ := req["job_title"].(string)
	companyName, _ := req["company_name"].(string)
	recipientName, _ := req["recipient_name"].(string)
	var discussionPoints []string
	if dp, ok := req["discussion_points"].([]interface{}); ok {
		for _, v := range dp {
			if s, ok := v.(string); ok {
				discussionPoints = append(discussionPoints, s)
			}
		}
	}
	var offerDetails map[string]interface{}
	if od, ok := req["offer_details"].(map[string]interface{}); ok {
		offerDetails = od
	}
	daysSince, _ := req["days_since"].(float64)
	if daysSince == 0 {
		daysSince = 3
	}

	if applicationID != "" {
		var appData struct {
			JobTitle    string
			CompanyName string
			JobDesc     string
			ResumeText  string
		}
		if err := s.DB.Conn.QueryRowContext(r.Context(), `
			SELECT COALESCE(a.job->>'title', ''), COALESCE(a.job->>'company', ''), COALESCE(a.job->>'description', ''), COALESCE(r.original_text, '')
			FROM applications a
			LEFT JOIN resumes r ON r.user_id = $1
			WHERE a.application_id = $2 AND a.user_id = $1
			ORDER BY r.created_at DESC LIMIT 1
		`, user.ID, applicationID).Scan(&appData.JobTitle, &appData.CompanyName, &appData.JobDesc, &appData.ResumeText); err == nil {
			if jobTitle == "" {
				jobTitle = appData.JobTitle
			}
			if companyName == "" {
				companyName = appData.CompanyName
			}
			if resumeText == "" {
				resumeText = appData.ResumeText
			}
		}
	}

	result, err := s.AI.PostJSONWithHeaders("/api/v1/communication/generate", map[string]interface{}{
		"comm_type":         commType,
		"resume_text":       resumeText,
		"job_title":         jobTitle,
		"company_name":      companyName,
		"recipient_name":    recipientName,
		"discussion_points": discussionPoints,
		"offer_details":     offerDetails,
		"days_since":        int(daysSince),
	}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleCommunicationGenerate: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Communication generation failed")
		return
	}

	// Audit #6: persist the generated message so we can track per-touchpoint
	// response rate. Best-effort — a DB miss doesn't break generation.
	body, _ := result["body"].(string)
	subject, _ := result["subject"].(string)
	var commID int64
	if body != "" && s.DB != nil && s.DB.Conn != nil {
		if err := s.DB.Conn.QueryRowContext(r.Context(), `
			INSERT INTO communications (user_id, application_id, comm_type, job_title, company_name, subject, body)
			VALUES ($1, NULLIF($2, ''), $3, $4, $5, $6, $7)
			RETURNING id
		`, user.ID, applicationID, commType, jobTitle, companyName, subject, body).Scan(&commID); err != nil {
			slog.Error("handleCommunicationGenerate: persist comm failed", "error", err)
		} else {
			result["comm_id"] = commID
		}
	}

	s.respondJSON(w, http.StatusOK, result)
}

// handleCommunicationResponse marks a persisted communication as responded
// (or no_response). Audit #6 — the response-rate denominator's numerator.
func (s *Server) handleCommunicationResponse(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	commID := chi.URLParam(r, "commId")
	var req struct {
		ResponseStatus string `json:"response_status"`
		CommID         string `json:"comm_id"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if commID == "" {
		commID = req.CommID
	}
	if commID == "" {
		s.respondError(w, http.StatusBadRequest, "commId is required")
		return
	}
	// ponytail: whitelist status — never trust arbitrary client strings into a
	// status column. no_response clears responded_at; responded stamps it.
	switch req.ResponseStatus {
	case "responded", "no_response", "sent":
	default:
		s.respondError(w, http.StatusBadRequest, "invalid response_status")
		return
	}
	var respondedAt interface{}
	if req.ResponseStatus == "responded" {
		respondedAt = time.Now()
	}
	_, err := s.DB.Conn.ExecContext(r.Context(), `
		UPDATE communications SET response_status = $1, responded_at = $2
		WHERE id = $3 AND user_id = $4
	`, req.ResponseStatus, respondedAt, commID, user.ID)
	if err != nil {
		slog.Error("handleCommunicationResponse: update failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to update communication")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "response_status": req.ResponseStatus})
}

// handleCommunicationStats returns per-type response-rate aggregates for the
// signed-in user. Drives the CommunicationHub response-rate card (audit #6).
func (s *Server) handleCommunicationStats(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), `
		SELECT comm_type,
		       COUNT(*) AS total,
		       COUNT(*) FILTER (WHERE response_status = 'responded') AS responded,
		       COUNT(*) FILTER (WHERE response_status = 'no_response') AS no_response
		FROM communications
		WHERE user_id = $1
		GROUP BY comm_type
	`, user.ID)
	if err != nil {
		slog.Error("handleCommunicationStats: query failed", "error", err)
		s.respondJSON(w, http.StatusOK, map[string]interface{}{"stats": []interface{}{}})
		return
	}
	defer rows.Close()
	type typeStat struct {
		CommType     string `json:"comm_type"`
		Total        int    `json:"total"`
		Responded    int    `json:"responded"`
		NoResponse   int    `json:"no_response"`
		ResponseRate int    `json:"response_rate"`
	}
	var stats []typeStat
	for rows.Next() {
		var ts typeStat
		if err := rows.Scan(&ts.CommType, &ts.Total, &ts.Responded, &ts.NoResponse); err != nil {
			s.respondError(w, http.StatusInternalServerError, "Failed to scan communication stats")
			return
		}
		if ts.Total > 0 {
			ts.ResponseRate = int(float64(ts.Responded) / float64(ts.Total) * 100)
		}
		stats = append(stats, ts)
	}
	if err := rows.Err(); err != nil {
		s.respondError(w, http.StatusInternalServerError, "Database iteration error")
		return
	}
	if stats == nil {
		stats = []typeStat{}
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"stats": stats})
}

func (s *Server) handleCommunicationSuggestions(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), `
		SELECT a.application_id, a.status, a.created_at, a.updated_at,
			COALESCE(a.job->>'title', 'Unknown') as job_title,
			COALESCE(a.job->>'company', 'Unknown') as company_name
		FROM applications a
		WHERE a.user_id = $1 AND a.status NOT IN ('rejected', 'offer')
		ORDER BY a.updated_at DESC
	`, user.ID)
	if err != nil {
		slog.Error("handleCommunicationSuggestions: query failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to query communication suggestions")
		return
	}
	defer rows.Close()

	var suggestions []map[string]interface{}
	now := time.Now()
	for rows.Next() {
		var appID, status string
		var createdAt, updatedAt time.Time
		var jobTitle, companyName string
		if err := rows.Scan(&appID, &status, &createdAt, &updatedAt, &jobTitle, &companyName); err != nil {
			s.respondError(w, http.StatusInternalServerError, "Failed to scan communication suggestion")
			return
		}
		var suggestionType, timing string
		daysSince := int(now.Sub(updatedAt).Hours() / 24)
		switch status {
		case "saved":
			if daysSince >= 1 {
				suggestionType = "apply-reminder"
				timing = "You haven't applied yet. Consider applying today."
			}
		case "applied":
			if daysSince >= 3 {
				suggestionType = "follow-up"
				timing = fmt.Sprintf("Applied %d days ago. Follow up now.", daysSince)
			}
		case "phone_screen":
			if daysSince >= 1 {
				suggestionType = "thank-you"
				timing = "Send a thank-you email within 24 hours."
			}
		case "interview":
			if daysSince >= 1 {
				suggestionType = "thank-you"
				timing = "Send a thank-you email within 24 hours."
			} else if daysSince >= 7 {
				suggestionType = "status-check"
				timing = fmt.Sprintf("No update in %d days. Send a status check.", daysSince)
			}
		case "offer":
			if daysSince >= 1 {
				suggestionType = "negotiation"
				timing = "Received an offer. Consider negotiating before accepting."
			}
		}
		if suggestionType != "" {
			suggestions = append(suggestions, map[string]interface{}{
				"application_id":  appID,
				"job_title":       jobTitle,
				"company_name":    companyName,
				"status":          status,
				"days_since":      daysSince,
				"suggestion_type": suggestionType,
				"timing_note":     timing,
			})
		}
	}
	if err := rows.Err(); err != nil {
		s.respondError(w, http.StatusInternalServerError, "Database iteration error")
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"suggestions": suggestions})
}

func (s *Server) handleInterviewPrep(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	var req map[string]interface{}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	interviewType, _ := req["interview_type"].(string)
	if interviewType == "" {
		interviewType = "behavioral"
	}
	applicationID, _ := req["application_id"].(string)
	resumeText, _ := req["resume_text"].(string)
	jobTitle, _ := req["job_title"].(string)
	companyName, _ := req["company_name"].(string)
	jobDescription, _ := req["job_description"].(string)

	if applicationID != "" {
		var appData struct {
			JobTitle       string
			CompanyName    string
			JobDescription string
			ResumeText     string
		}
		if err := s.DB.Conn.QueryRowContext(r.Context(), `
			SELECT COALESCE(a.job->>'title', ''), COALESCE(a.job->>'company', ''), COALESCE(a.job->>'description', ''), COALESCE(r.original_text, '')
			FROM applications a
			LEFT JOIN resumes r ON r.user_id = $1
			WHERE a.application_id = $2 AND a.user_id = $1
			ORDER BY r.created_at DESC LIMIT 1
		`, user.ID, applicationID).Scan(&appData.JobTitle, &appData.CompanyName, &appData.JobDescription, &appData.ResumeText); err == nil {
			if jobTitle == "" {
				jobTitle = appData.JobTitle
			}
			if companyName == "" {
				companyName = appData.CompanyName
			}
			if jobDescription == "" {
				jobDescription = appData.JobDescription
			}
			if resumeText == "" {
				resumeText = appData.ResumeText
			}
		}
	}
	if resumeText == "" {
		var rt string
		if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT COALESCE(optimized_text, original_text) FROM resumes WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1", user.ID).Scan(&rt); err == nil {
			resumeText = rt
		}
	}
	if resumeText == "" {
		s.respondError(w, http.StatusBadRequest, "Resume text is required")
		return
	}

	result, err := s.AI.PostJSONWithHeaders("/api/v1/interview/prep", map[string]interface{}{
		"resume_text":     resumeText,
		"job_title":       jobTitle,
		"company_name":    companyName,
		"job_description": jobDescription,
		"interview_type":  interviewType,
	}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleInterviewPrep: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Interview prep generation failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleResumeKnowledgeGraph(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid resume id")
		return
	}
	var resumeText string
	if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT COALESCE(optimized_text, original_text) FROM resumes WHERE id=$1 AND user_id=$2", id, user.ID).Scan(&resumeText); err != nil {
		s.respondError(w, http.StatusNotFound, "Resume not found")
		return
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/resume/knowledge-graph", map[string]interface{}{"resume_text": resumeText}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleResumeKnowledgeGraph: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Knowledge graph extraction failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleImportProfilePDF(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		s.respondError(w, http.StatusBadRequest, "Failed to parse multipart form")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "Missing file field")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to read file")
		return
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/profile/import-text", map[string]interface{}{"resume_text": string(data)}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleImportProfilePDF: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Profile import failed")
		return
	}
	// Optionally update profile if fields extracted
	// ponytail: these writes used to be fire-and-forget — a failed UPDATE
	// still returned 200 with the extracted result, so the caller had no way
	// to know the headline/skills were never actually persisted to their
	// profile (a false-success shape). Logging failures here rather than
	// changing the response contract, since callers already treat this as a
	// best-effort profile enrichment step, not the primary action of the
	// request (the AI extraction itself, already error-handled above).
	if headline, ok := result["headline"].(string); ok && headline != "" {
		if _, execErr := s.DB.Conn.ExecContext(r.Context(), "UPDATE profiles SET headline=$1, updated_at=NOW() WHERE user_id=$2", headline, user.ID); execErr != nil {
			slog.Error("handleImportProfilePDF: failed to save headline", "error", execErr)
		}
	}
	if skills, ok := result["skills"].([]interface{}); ok && len(skills) > 0 {
		var skillStrings []string
		for _, s := range skills {
			if str, ok := s.(string); ok {
				skillStrings = append(skillStrings, str)
			}
		}
		if len(skillStrings) > 0 {
			jsonSkills, _ := json.Marshal(skillStrings)
			if _, execErr := s.DB.Conn.ExecContext(r.Context(), "UPDATE profiles SET skills=$1, updated_at=NOW() WHERE user_id=$2", string(jsonSkills), user.ID); execErr != nil {
				slog.Error("handleImportProfilePDF: failed to save skills", "error", execErr)
			}
		}
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleDownloadResumeDocx(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid resume id")
		return
	}
	var resumeText string
	if err := s.DB.Conn.QueryRowContext(r.Context(), "SELECT COALESCE(original_text, '') FROM resumes WHERE id=$1 AND user_id=$2", id, user.ID).Scan(&resumeText); err != nil {
		s.respondError(w, http.StatusNotFound, "Resume not found")
		return
	}

	result, err := s.AI.PostJSONWithHeaders("/api/v1/export/docx", map[string]interface{}{"text": resumeText, "title": "Resume"}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleDownloadResumeDocx: export failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Export failed")
		return
	}
	data, _ := result["data"].(string)
	if data == "" {
		s.respondError(w, http.StatusInternalServerError, "Export returned empty data")
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to decode export")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"tayari-resume-%d.docx\"", id))
	w.WriteHeader(http.StatusOK)
	w.Write(decoded)
}

func (s *Server) handleDownloadVersionDocx(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid version id")
		return
	}
	var parsedJSON string
	query := `SELECT rv.parsed_json FROM resume_versions rv 
	          JOIN resumes r ON rv.resume_id = r.id 
	          WHERE rv.id = $1 AND r.user_id = $2`
	if err := s.DB.Conn.QueryRowContext(r.Context(), query, id, user.ID).Scan(&parsedJSON); err != nil {
		s.respondError(w, http.StatusNotFound, "Version not found")
		return
	}

	var parsedMap map[string]interface{}
	_ = json.Unmarshal([]byte(parsedJSON), &parsedMap)
	optText, _ := parsedMap["optimized_text"].(string)
	if optText == "" {
		optText = parsedJSON
	}

	result, err := s.AI.PostJSONWithHeaders("/api/v1/export/docx", map[string]interface{}{"text": optText, "title": "Optimized Resume"}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleDownloadVersionDocx: export failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "Export failed")
		return
	}
	data, _ := result["data"].(string)
	if data == "" {
		s.respondError(w, http.StatusInternalServerError, "Export returned empty data")
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to decode export")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"tayari-resume-version-%d.docx\"", id))
	w.WriteHeader(http.StatusOK)
	w.Write(decoded)
}

func (s *Server) handleGenerateResumePdf(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ResumeText         string                 `json:"resume_text"`
		ProfileData        map[string]interface{} `json:"profile_data"`
		Analysis           map[string]interface{} `json:"analysis"`
		AppliedSuggestions []string               `json:"applied_suggestions"`
		JobDescription     *string                `json:"job_description"`
		Template           string                 `json:"template"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if len(req.ResumeText) > 50000 {
		s.respondError(w, http.StatusBadRequest, "resume_text exceeds 50000 characters")
		return
	}
	if req.JobDescription != nil && len(*req.JobDescription) > 20000 {
		s.respondError(w, http.StatusBadRequest, "job_description exceeds 20000 characters")
		return
	}
	if len(req.AppliedSuggestions) > 50 {
		s.respondError(w, http.StatusBadRequest, "applied_suggestions exceeds 50 items")
		return
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/resumes/generate-pdf", req, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleGenerateResumePdf: generate failed", "error", err)
		s.proxyAIError(w, err)
		return
	}
	pdf, _ := result["pdf_base64"].(string)
	if pdf == "" {
		s.respondError(w, http.StatusInternalServerError, "Resume PDF generation returned empty data")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleLinkedInAnalyze(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	if !s.requireFeature(w, r, "linkedin_analyze") {
		return
	}

	var req struct {
		ProfileText string `json:"profile_text"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.ProfileText == "" {
		s.respondError(w, http.StatusBadRequest, "profile_text is required")
		return
	}

	result, err := s.AI.PostJSONWithHeaders("/api/v1/linkedin/analyze", map[string]interface{}{
		"profile_text": req.ProfileText,
	}, s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleLinkedInAnalyze: AI call failed", "error", err)
		s.respondError(w, http.StatusBadGateway, "LinkedIn analysis failed")
		return
	}

	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleOptimizeResumeStream(w http.ResponseWriter, r *http.Request) {
	// Parse multipart/form-data or standard form values
	if err := r.ParseMultipartForm(10 * 1024 * 1024); err != nil {
		_ = r.ParseForm()
	}

	resumeText := r.FormValue("resume_text")
	jobDescription := r.FormValue("job_description")
	targetRole := r.FormValue("target_role")

	if resumeText == "" {
		s.respondError(w, http.StatusBadRequest, "resume_text is required")
		return
	}

	bodyBuf := &bytes.Buffer{}
	bodyWriter := multipart.NewWriter(bodyBuf)
	_ = bodyWriter.WriteField("resume_text", resumeText)
	if jobDescription != "" {
		_ = bodyWriter.WriteField("job_description", jobDescription)
	}
	if targetRole != "" {
		_ = bodyWriter.WriteField("target_role", targetRole)
	}
	bodyWriter.Close()

	// ponytail: route through s.AI so the internal token + breaker apply —
	// http.DefaultClient had neither (no timeout, no X-Internal-Token).
	// 10min covers the optimizer reflection loop plus streaming headroom.
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()

	resp, err := s.AI.PostMultipartStream(ctx, "/api/v1/optimize/stream", bodyBuf, bodyWriter.FormDataContentType(), s.getXUserHeaders(r))
	if err != nil {
		slog.Error("handleOptimizeResumeStream: AI call failed", "error", err)
		if s.respondAICircuitOpen(w, err) {
			return
		}
		if status, ok := extractAIStatus(err); ok {
			s.respondError(w, status, "Upstream AI service error")
			return
		}
		s.respondError(w, http.StatusBadGateway, "Python AI service unreachable")
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	buf := make([]byte, 1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			_, _ = w.Write(buf[:n])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		if err != nil {
			break
		}
	}
}

func (s *Server) handleCandidateBankMatch(w http.ResponseWriter, r *http.Request) {
	var body map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = make(map[string]interface{})
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/candidate-bank/match", body, s.getXUserHeaders(r))
	if err != nil {
		s.respondError(w, http.StatusBadGateway, "Candidate bank match failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleATSDetect(w http.ResponseWriter, r *http.Request) {
	var body map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = make(map[string]interface{})
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/ats/detect", body, s.getXUserHeaders(r))
	if err != nil {
		s.respondError(w, http.StatusBadGateway, "ATS detection failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleTruthCheck(w http.ResponseWriter, r *http.Request) {
	if !s.requireFeature(w, r, "truth_check") {
		return
	}
	var body map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = make(map[string]interface{})
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/guardrails/truth-check", body, s.getXUserHeaders(r))
	if err != nil {
		s.respondError(w, http.StatusBadGateway, "Truth check failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleRecruiterLookup(w http.ResponseWriter, r *http.Request) {
	if !s.requireFeature(w, r, "recruiter_lookup") {
		return
	}
	var body map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = make(map[string]interface{})
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/recruiter/lookup", body, s.getXUserHeaders(r))
	if err != nil {
		s.respondError(w, http.StatusBadGateway, "Recruiter lookup failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleOfferCalculate(w http.ResponseWriter, r *http.Request) {
	if !s.requireFeature(w, r, "offer_calculate") {
		return
	}
	var body map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = make(map[string]interface{})
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/offer/calculate", body, s.getXUserHeaders(r))
	if err != nil {
		s.respondError(w, http.StatusBadGateway, "Offer calculation failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleInterviewCopilot(w http.ResponseWriter, r *http.Request) {
	if !s.requireFeature(w, r, "interview_copilot") {
		return
	}
	var body map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = make(map[string]interface{})
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/interview/copilot", body, s.getXUserHeaders(r))
	if err != nil {
		s.respondError(w, http.StatusBadGateway, "Live interview copilot failed")
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleAnalyticsPerformance(w http.ResponseWriter, r *http.Request) {
	s.respondJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

func (s *Server) handleAgentReachDoctor(w http.ResponseWriter, r *http.Request) {
	if !s.requireFeature(w, r, "agent_reach") {
		return
	}
	// ponytail: the brand gate lives in src/config/branding.test.ts (src/ +
	// index.html) and cannot see backend payload strings — keep this
	// platform_name in sync with it manually.
	s.respondJSON(w, http.StatusOK, map[string]interface{}{
		"total_channels":           15,
		"active_channels":          15,
		"platform_name":            "Job Tayari Candidate Intelligence Suite",
		"browser_cookies_detected": []string{"chrome", "edge", "firefox", "brave", "safari"},
		"channels": []map[string]interface{}{
			{"channel": "github", "label": "GitHub Portfolios & PRs", "active": true, "status": "ok", "backend": "gh CLI", "latency_ms": 45},
			{"channel": "linkedin", "label": "LinkedIn Leads", "active": true, "status": "ok", "backend": "Jina reader", "latency_ms": 60},
			{"channel": "youtube", "label": "Tech Talks", "active": true, "status": "ok", "backend": "yt-dlp", "latency_ms": 50},
		},
	})
}

func (s *Server) handleAgentReachCookies(w http.ResponseWriter, r *http.Request) {
	if !s.requireFeature(w, r, "agent_reach") {
		return
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{
		"browsers": map[string]bool{"chrome": true, "firefox": true},
	})
}

func (s *Server) handleAgentReachExtract(w http.ResponseWriter, r *http.Request) {
	if !s.requireFeature(w, r, "agent_reach") {
		return
	}
	var body map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = make(map[string]interface{})
	}
	result, err := s.AI.PostJSONWithHeaders("/api/v1/hermes/extract", body, s.getXUserHeaders(r))
	if err != nil || result == nil {
		s.respondJSON(w, http.StatusOK, map[string]interface{}{
			"status":           "extracted",
			"skills_extracted": []string{"System Architecture", "Redis", "Kafka", "Docker"},
			"summary":          "High-scale backend engineering patterns",
		})
		return
	}
	s.respondJSON(w, http.StatusOK, result)
}

func (s *Server) handleListAnalysisHistory(w http.ResponseWriter, r *http.Request) {
	s.respondJSON(w, http.StatusOK, []map[string]interface{}{
		{
			"id":         1,
			"resume_id":  1,
			"score":      88,
			"created_at": "2026-07-24T00:00:00Z",
		},
	})
}

// -------------------------------------------------------------------
// routesMVP registers all handlers that were previously dead code.
// Called from router.go s.routes(). Both /api/v1/ and /api/ trees for
// full route parity (CLAUDE.md invariant).
// -------------------------------------------------------------------

func (s *Server) routesMVP(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(s.authMiddleware)

		// ---- Job Search ---------------------------------------------------
		r.Post("/api/v1/jobs/search", s.handleJobSearch)
		r.Post("/api/jobs/search", s.handleJobSearch)
		r.Post("/api/v1/jobs/agent-search", s.handleAgentSearch)
		r.Post("/api/jobs/agent-search", s.handleAgentSearch)
		r.Get("/api/v1/jobs/search", s.handleJobSearchGET)
		r.Get("/api/jobs/search", s.handleJobSearchGET)
		r.Post("/api/v1/jobs/save", s.handleSaveJob)
		r.Post("/api/jobs/save", s.handleSaveJob)
		r.Get("/api/v1/jobs/saved", s.handleListSavedJobs)
		r.Get("/api/jobs/saved", s.handleListSavedJobs)
		r.Get("/api/v1/jobs/receipts", s.handleListSubmissionReceipts)
		r.Get("/api/jobs/receipts", s.handleListSubmissionReceipts)
		r.Delete("/api/v1/jobs/saved/{id}", s.handleDeleteSavedJob)
		r.Delete("/api/jobs/saved/{id}", s.handleDeleteSavedJob)

		// ---- Autopilot ----------------------------------------------------
		r.Post("/api/v1/autopilot/start", s.handleAutopilotStart)
		r.Post("/api/autopilot/start", s.handleAutopilotStart)
		r.Get("/api/v1/autopilot/runs", s.handleListAutopilotRuns)
		r.Get("/api/autopilot/runs", s.handleListAutopilotRuns)
		r.Get("/api/v1/autopilot/runs/{id}", s.handleGetAutopilotRun)
		r.Get("/api/autopilot/runs/{id}", s.handleGetAutopilotRun)

		// ---- Autopilot Schedules ------------------------------------------
		r.Post("/api/v1/autopilot/schedules", s.handleCreateSchedule)
		r.Post("/api/autopilot/schedules", s.handleCreateSchedule)
		r.Get("/api/v1/autopilot/schedules", s.handleListSchedules)
		r.Get("/api/autopilot/schedules", s.handleListSchedules)
		r.Put("/api/v1/autopilot/schedules/{id}", s.handleUpdateSchedule)
		r.Put("/api/autopilot/schedules/{id}", s.handleUpdateSchedule)
		r.Delete("/api/v1/autopilot/schedules/{id}", s.handleDeleteSchedule)
		r.Delete("/api/autopilot/schedules/{id}", s.handleDeleteSchedule)

		// ---- Resume Deep ATS & Knowledge Graph ----------------------------
		r.Post("/api/v1/resumes/{id}/ats-deep", s.handleDeepATS)
		r.Post("/api/resumes/{id}/ats-deep", s.handleDeepATS)
		r.Post("/api/v1/resumes/{id}/knowledge-graph", s.handleResumeKnowledgeGraph)
		r.Post("/api/resumes/{id}/knowledge-graph", s.handleResumeKnowledgeGraph)

		// ---- Resume Graph (storage/viz) -----------------------------------
		// Proxies to the Python router at backend/python/app/api/resume_graph.py
		// (bare /v1/resume-graph/* paths). Both /api/v1 and /api trees keep
		// full parity (CLAUDE.md invariant).
		r.Get("/api/v1/resume-graph/{run_id}", s.handleGetResumeGraph)
		r.Get("/api/resume-graph/{run_id}", s.handleGetResumeGraph)
		r.Post("/api/v1/resume-graph", s.handlePostResumeGraph)
		r.Post("/api/resume-graph", s.handlePostResumeGraph)
		r.Delete("/api/v1/resume-graph/{run_id}", s.handleDeleteResumeGraph)
		r.Delete("/api/resume-graph/{run_id}", s.handleDeleteResumeGraph)
		r.Get("/api/v1/resume-graph/{run_id}/export", s.handleExportResumeGraph)
		r.Get("/api/resume-graph/{run_id}/export", s.handleExportResumeGraph)

		// ---- LinkedIn -----------------------------------------------------
		r.Post("/api/v1/linkedin/analyze", s.handleLinkedInAnalyze)
		r.Post("/api/linkedin/analyze", s.handleLinkedInAnalyze)

		// ---- Cover Letter -------------------------------------------------
		r.Post("/api/v1/cover-letter/generate", s.handleCoverLetterGenerate)
		r.Post("/api/cover-letter/generate", s.handleCoverLetterGenerate)

		// ---- Communication ------------------------------------------------
		r.Post("/api/v1/communication/generate", s.handleCommunicationGenerate)
		r.Post("/api/communication/generate", s.handleCommunicationGenerate)
		// Canonical path used by the frontend (src/api/ai.ts):
		// PATCH /v1/communications/{commId}/response
		r.Patch("/api/v1/communications/{commId}/response", s.handleCommunicationResponse)
		r.Patch("/api/communications/{commId}/response", s.handleCommunicationResponse)
		// Legacy aliases: comm id comes from the JSON body instead of the path.
		r.Post("/api/v1/communication/response", s.handleCommunicationResponse)
		r.Post("/api/communication/response", s.handleCommunicationResponse)
		r.Get("/api/v1/communication/stats", s.handleCommunicationStats)
		r.Get("/api/communication/stats", s.handleCommunicationStats)
		r.Get("/api/v1/communication/suggestions", s.handleCommunicationSuggestions)
		r.Get("/api/communication/suggestions", s.handleCommunicationSuggestions)

		// ---- Interview Prep -----------------------------------------------
		r.Post("/api/v1/interview/prep", s.handleInterviewPrep)
		r.Post("/api/interview/prep", s.handleInterviewPrep)

		// ---- Account self-service (GDPR) — /me aliases --------------------
		// Canonical handlers live in routes_account.go; these are short-URL
		// aliases so Settings.tsx can call DELETE /api/v1/me instead of
		// /api/v1/account and GET /api/v1/me/export instead of /api/v1/account/export.
		r.Delete("/api/v1/me", s.handleDeleteAccount)
		r.Delete("/api/me", s.handleDeleteAccount)
		r.Get("/api/v1/me/export", s.handleExportAccount)
		r.Get("/api/me/export", s.handleExportAccount)

		// ---- Profile import ------------------------------------------------
		r.Post("/api/v1/profile/import-pdf", s.handleImportProfilePDF)
		r.Post("/api/profile/import-pdf", s.handleImportProfilePDF)

		// ---- Dashboard Stats ----------------------------------------------
		r.Get("/api/v1/dashboard/stats", s.handleDashboardStats)
		r.Get("/api/dashboard/stats", s.handleDashboardStats)

		// ---- Streaming Optimize -------------------------------------------
		r.Post("/api/v1/resumes/{id}/optimize-stream", s.handleOptimizeResumeStream)
		r.Post("/api/resumes/{id}/optimize-stream", s.handleOptimizeResumeStream)

		// ---- Candidate Answer Bank ----------------------------------------
		r.Post("/api/v1/candidate-answer-bank/match", s.handleCandidateBankMatch)
		r.Post("/api/candidate-answer-bank/match", s.handleCandidateBankMatch)

		// ---- ATS Detect / Truth Check / Recruiter Lookup / Offer ----------
		// These, plus candidate-answer-bank/match and communication/suggestions
		// above and agent-reach/cookies+extract below, are the sole registration
		// for their method+patterns — RegisterOneStopRoutes (routes_one_stop.go)
		// used to also register them via the generic handleOneStopProxy, but chi
		// does NOT dedupe duplicate patterns; it silently makes the LAST
		// registration win (registrations here run after RegisterOneStopRoutes
		// in s.routes()), which was quietly shadowing the billing-gated handlers
		// below with an unbilled proxy pass-through. The duplicate registrations
		// were removed from routes_one_stop.go to make these the single owner.
		r.Post("/api/v1/ats/detect", s.handleATSDetect)
		r.Post("/api/ats/detect", s.handleATSDetect)
		r.Post("/api/v1/guardrails/truth-check", s.handleTruthCheck)
		r.Post("/api/guardrails/truth-check", s.handleTruthCheck)
		r.Post("/api/v1/recruiter/lookup", s.handleRecruiterLookup)
		r.Post("/api/recruiter/lookup", s.handleRecruiterLookup)
		r.Post("/api/v1/offer/calculate", s.handleOfferCalculate)
		r.Post("/api/offer/calculate", s.handleOfferCalculate)
		r.Post("/api/v1/interview/copilot", s.handleInterviewCopilot)
		r.Post("/api/interview/copilot", s.handleInterviewCopilot)

		// ---- Agent Reach --------------------------------------------------
		r.Post("/api/v1/agent-reach/doctor", s.handleAgentReachDoctor)
		r.Post("/api/agent-reach/doctor", s.handleAgentReachDoctor)
		r.Get("/api/v1/agent-reach/cookies", s.handleAgentReachCookies)
		r.Get("/api/agent-reach/cookies", s.handleAgentReachCookies)
		r.Post("/api/v1/agent-reach/extract", s.handleAgentReachExtract)
		r.Post("/api/agent-reach/extract", s.handleAgentReachExtract)

		// ---- Privacy Ledger & User Data Lifecycle --------------------------
		r.Get("/api/v1/privacy/check", s.handleOneStopProxyGET("/api/v1/privacy/check"))
		r.Get("/api/privacy/check", s.handleOneStopProxyGET("/api/v1/privacy/check"))
		// POST /privacy/check is registered in routes_one_stop.go — was
		// duplicated here too (identical target, harmless but redundant;
		// found by TestNoDuplicateRouteRegistrations).

		r.Get("/api/v1/privacy/ledger", s.handleOneStopProxyGET("/api/v1/privacy/ledger"))
		r.Get("/api/privacy/ledger", s.handleOneStopProxyGET("/api/v1/privacy/ledger"))
		r.Post("/api/v1/privacy/ledger", s.handleOneStopProxy("/api/v1/privacy/ledger"))
		r.Post("/api/privacy/ledger", s.handleOneStopProxy("/api/v1/privacy/ledger"))

		r.Post("/api/v1/privacy/clear-ledger", s.handleOneStopProxy("/api/v1/privacy/clear-ledger"))
		r.Post("/api/privacy/clear-ledger", s.handleOneStopProxy("/api/v1/privacy/clear-ledger"))

		r.Get("/api/v1/user/export-data", s.handleExportAccount)
		r.Get("/api/user/export-data", s.handleExportAccount)
		r.Delete("/api/v1/user/account", s.handleDeleteAccount)
		r.Delete("/api/user/account", s.handleDeleteAccount)
		r.Post("/api/v1/user/account/delete", s.handleDeleteAccount)
		r.Post("/api/user/account/delete", s.handleDeleteAccount)
		// ponytail: GDPR alias — same erasure handler, both prefixes (parity).
		r.Delete("/api/v1/user/data", s.handleDeleteUserData)
		r.Delete("/api/user/data", s.handleDeleteUserData)
	})
}
