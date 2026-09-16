package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"tayari-backend/internal/models"
)

type experimentRequest struct {
	Title       string  `json:"title"`
	Hypothesis  string  `json:"hypothesis"`
	TargetRole  string  `json:"target_role"`
	Signal      string  `json:"signal"`
	ActionTaken string  `json:"action_taken"`
	Result      string  `json:"result"`
	Decision    string  `json:"decision"`
	Status      string  `json:"status"`
	StartedAt   *string `json:"started_at"`
	CompletedAt *string `json:"completed_at"`
}

type activationEventRequest struct {
	EventName  string                 `json:"event_name"`
	SessionID  string                 `json:"session_id"`
	Metadata   map[string]interface{} `json:"metadata"`
	OccurredAt *string                `json:"occurred_at"`
}

type receiptRequest struct {
	ArtifactType       string        `json:"artifact_type"`
	ArtifactID         string        `json:"artifact_id"`
	TargetRole         string        `json:"target_role"`
	CompanyName        string        `json:"company_name"`
	Requirements       []interface{} `json:"requirements"`
	Evidence           []interface{} `json:"evidence"`
	Gaps               []interface{} `json:"gaps"`
	VerificationStatus string        `json:"verification_status"`
	UserConfirmed      bool          `json:"user_confirmed"`
}

func currentUser(r *http.Request) (*models.User, bool) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	return user, ok && user != nil
}

func (s *Server) routesLearningLoop(r chi.Router) {
	r.Get("/api/v1/experiments", s.handleListExperiments)
	r.Post("/api/v1/experiments", s.handleCreateExperiment)
	r.Patch("/api/v1/experiments/{id}", s.handleUpdateExperiment)
	r.Get("/api/experiments", s.handleListExperiments)
	r.Post("/api/experiments", s.handleCreateExperiment)
	r.Patch("/api/experiments/{id}", s.handleUpdateExperiment)
	r.Post("/api/v1/activation-events", s.handleCreateActivationEvent)
	r.Get("/api/v1/activation-events", s.handleListActivationEvents)
	r.Post("/api/activation-events", s.handleCreateActivationEvent)
	r.Get("/api/activation-events", s.handleListActivationEvents)
	r.Post("/api/v1/generation-receipts", s.handleCreateGenerationReceipt)
	r.Get("/api/v1/generation-receipts", s.handleListGenerationReceipts)
	r.Patch("/api/v1/generation-receipts/{id}", s.handleUpdateGenerationReceipt)
	r.Post("/api/generation-receipts", s.handleCreateGenerationReceipt)
	r.Get("/api/generation-receipts", s.handleListGenerationReceipts)
	r.Patch("/api/generation-receipts/{id}", s.handleUpdateGenerationReceipt)
}

func decodeLearningJSON(r *http.Request, dst interface{}) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 256*1024)).Decode(dst)
}

func (s *Server) handleListExperiments(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		s.respondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), `SELECT id,title,hypothesis,COALESCE(target_role,''),COALESCE(signal,''),COALESCE(action_taken,''),COALESCE(result,''),COALESCE(decision,''),status,started_at,completed_at,created_at,updated_at FROM career_experiments WHERE user_id=$1 ORDER BY updated_at DESC LIMIT 100`, user.ID)
	if err != nil {
		s.respondError(w, http.StatusInternalServerError, "Failed to list experiments")
		return
	}
	defer rows.Close()
	out := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id uuid.UUID
		var title, hypothesis, targetRole, signal, action, result, decision, status string
		var started, completed, created, updated sql.NullTime
		if err := rows.Scan(&id, &title, &hypothesis, &targetRole, &signal, &action, &result, &decision, &status, &started, &completed, &created, &updated); err != nil {
			s.respondError(w, 500, "Failed to read experiments")
			return
		}
		out = append(out, map[string]interface{}{"id": id, "title": title, "hypothesis": hypothesis, "target_role": targetRole, "signal": signal, "action_taken": action, "result": result, "decision": decision, "status": status, "started_at": nullTime(started), "completed_at": nullTime(completed), "created_at": nullTime(created), "updated_at": nullTime(updated)})
	}
	s.respondJSON(w, http.StatusOK, map[string]interface{}{"experiments": out})
}

func nullTime(v sql.NullTime) interface{} {
	if !v.Valid {
		return nil
	}
	return v.Time
}

func validateExperiment(req experimentRequest) string {
	if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.Hypothesis) == "" {
		return "title and hypothesis are required"
	}
	if req.Status != "" && req.Status != "planned" && req.Status != "running" && req.Status != "completed" && req.Status != "abandoned" {
		return "invalid experiment status"
	}
	return ""
}

func (s *Server) handleCreateExperiment(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		s.respondError(w, 401, "Unauthorized")
		return
	}
	var req experimentRequest
	if err := decodeLearningJSON(r, &req); err != nil {
		s.respondError(w, 400, "Invalid request body")
		return
	}
	if msg := validateExperiment(req); msg != "" {
		s.respondError(w, 400, msg)
		return
	}
	status := req.Status
	if status == "" {
		status = "planned"
	}
	var id uuid.UUID
	var created, updated time.Time
	err := s.DB.Conn.QueryRowContext(r.Context(), `INSERT INTO career_experiments (user_id,title,hypothesis,target_role,signal,action_taken,result,decision,status,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW(),NOW()) RETURNING id,created_at,updated_at`, user.ID, strings.TrimSpace(req.Title), strings.TrimSpace(req.Hypothesis), req.TargetRole, req.Signal, req.ActionTaken, req.Result, req.Decision, status).Scan(&id, &created, &updated)
	if err != nil {
		s.respondError(w, 500, "Failed to create experiment")
		return
	}
	s.respondJSON(w, 201, map[string]interface{}{"id": id, "title": req.Title, "hypothesis": req.Hypothesis, "target_role": req.TargetRole, "signal": req.Signal, "action_taken": req.ActionTaken, "result": req.Result, "decision": req.Decision, "status": status, "created_at": created, "updated_at": updated})
}

func (s *Server) handleUpdateExperiment(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		s.respondError(w, 401, "Unauthorized")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.respondError(w, 400, "Invalid experiment id")
		return
	}
	var req experimentRequest
	if err = decodeLearningJSON(r, &req); err != nil {
		s.respondError(w, 400, "Invalid request body")
		return
	}
	if req.Status != "" && req.Status != "planned" && req.Status != "running" && req.Status != "completed" && req.Status != "abandoned" {
		s.respondError(w, 400, "invalid experiment status")
		return
	}
	_, err = s.DB.Conn.ExecContext(r.Context(), `UPDATE career_experiments SET title=COALESCE(NULLIF($1,''),title),hypothesis=COALESCE(NULLIF($2,''),hypothesis),target_role=COALESCE(NULLIF($3,''),target_role),signal=COALESCE(NULLIF($4,''),signal),action_taken=COALESCE(NULLIF($5,''),action_taken),result=COALESCE(NULLIF($6,''),result),decision=COALESCE(NULLIF($7,''),decision),status=COALESCE(NULLIF($8,''),status),started_at=CASE WHEN $8='running' AND started_at IS NULL THEN NOW() ELSE started_at END,completed_at=CASE WHEN $8='completed' THEN NOW() ELSE completed_at END,updated_at=NOW() WHERE id=$9 AND user_id=$10`, req.Title, req.Hypothesis, req.TargetRole, req.Signal, req.ActionTaken, req.Result, req.Decision, req.Status, id, user.ID)
	if err != nil {
		s.respondError(w, 500, "Failed to update experiment")
		return
	}
	s.respondJSON(w, 200, map[string]interface{}{"id": id, "updated": true})
}

func (s *Server) handleCreateActivationEvent(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		s.respondError(w, 401, "Unauthorized")
		return
	}
	var req activationEventRequest
	if err := decodeLearningJSON(r, &req); err != nil {
		s.respondError(w, 400, "Invalid request body")
		return
	}
	name := strings.TrimSpace(req.EventName)
	if name == "" || len(name) > 120 {
		s.respondError(w, 400, "event_name is required")
		return
	}
	metadata, _ := json.Marshal(req.Metadata)
	if req.Metadata == nil {
		metadata = []byte(`{}`)
	}
	var id uuid.UUID
	err := s.DB.Conn.QueryRowContext(r.Context(), `INSERT INTO activation_events (user_id,event_name,session_id,metadata) VALUES ($1,$2,$3,$4) RETURNING id`, user.ID, name, req.SessionID, metadata).Scan(&id)
	if err != nil {
		s.respondError(w, 500, "Failed to record activation event")
		return
	}
	s.respondJSON(w, 201, map[string]interface{}{"id": id, "accepted": true, "event_name": name})
}

func (s *Server) handleListActivationEvents(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		s.respondError(w, 401, "Unauthorized")
		return
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), `SELECT id,event_name,session_id,metadata,occurred_at FROM activation_events WHERE user_id=$1 ORDER BY occurred_at DESC LIMIT 200`, user.ID)
	if err != nil {
		s.respondError(w, 500, "Failed to list activation events")
		return
	}
	defer rows.Close()
	events := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id uuid.UUID
		var name, session string
		var metadata []byte
		var occurred time.Time
		if err := rows.Scan(&id, &name, &session, &metadata, &occurred); err != nil {
			s.respondError(w, 500, "Failed to read activation events")
			return
		}
		var m interface{}
		_ = json.Unmarshal(metadata, &m)
		events = append(events, map[string]interface{}{"id": id, "event_name": name, "session_id": session, "metadata": m, "occurred_at": occurred})
	}
	s.respondJSON(w, 200, map[string]interface{}{"events": events})
}

func (s *Server) handleCreateGenerationReceipt(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		s.respondError(w, 401, "Unauthorized")
		return
	}
	var req receiptRequest
	if err := decodeLearningJSON(r, &req); err != nil {
		s.respondError(w, 400, "Invalid request body")
		return
	}
	if req.ArtifactType != "resume" && req.ArtifactType != "cover_letter" {
		s.respondError(w, 400, "artifact_type must be resume or cover_letter")
		return
	}
	reqStatus := req.VerificationStatus
	if reqStatus == "" {
		reqStatus = "needs_review"
	}
	if reqStatus != "needs_review" && reqStatus != "verified" && reqStatus != "rejected" {
		s.respondError(w, 400, "invalid verification_status")
		return
	}
	requirements, _ := json.Marshal(req.Requirements)
	evidence, _ := json.Marshal(req.Evidence)
	gaps, _ := json.Marshal(req.Gaps)
	var id uuid.UUID
	var created time.Time
	err := s.DB.Conn.QueryRowContext(r.Context(), `INSERT INTO generation_receipts (user_id,artifact_type,artifact_id,target_role,company_name,requirements,evidence,gaps,verification_status,user_confirmed) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id,created_at`, user.ID, req.ArtifactType, req.ArtifactID, req.TargetRole, req.CompanyName, requirements, evidence, gaps, reqStatus, req.UserConfirmed).Scan(&id, &created)
	if err != nil {
		s.respondError(w, 500, "Failed to create generation receipt")
		return
	}
	s.respondJSON(w, 201, map[string]interface{}{"id": id, "artifact_type": req.ArtifactType, "verification_status": reqStatus, "user_confirmed": req.UserConfirmed, "created_at": created})
}

func (s *Server) handleListGenerationReceipts(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		s.respondError(w, 401, "Unauthorized")
		return
	}
	rows, err := s.DB.Conn.QueryContext(r.Context(), `SELECT id,artifact_type,COALESCE(artifact_id,''),COALESCE(target_role,''),COALESCE(company_name,''),requirements,evidence,gaps,verification_status,user_confirmed,created_at,updated_at FROM generation_receipts WHERE user_id=$1 ORDER BY created_at DESC LIMIT 100`, user.ID)
	if err != nil {
		s.respondError(w, 500, "Failed to list generation receipts")
		return
	}
	defer rows.Close()
	out := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id uuid.UUID
		var typ, aid, role, company, status string
		var requirements, evidence, gaps []byte
		var confirmed bool
		var created, updated time.Time
		if err := rows.Scan(&id, &typ, &aid, &role, &company, &requirements, &evidence, &gaps, &status, &confirmed, &created, &updated); err != nil {
			s.respondError(w, 500, "Failed to read generation receipts")
			return
		}
		out = append(out, map[string]interface{}{"id": id, "artifact_type": typ, "artifact_id": aid, "target_role": role, "company_name": company, "requirements": json.RawMessage(requirements), "evidence": json.RawMessage(evidence), "gaps": json.RawMessage(gaps), "verification_status": status, "user_confirmed": confirmed, "created_at": created, "updated_at": updated})
	}
	s.respondJSON(w, 200, map[string]interface{}{"receipts": out})
}

func (s *Server) handleUpdateGenerationReceipt(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		s.respondError(w, 401, "Unauthorized")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.respondError(w, 400, "Invalid receipt id")
		return
	}
	var req struct {
		VerificationStatus string `json:"verification_status"`
		UserConfirmed      bool   `json:"user_confirmed"`
	}
	if err := decodeLearningJSON(r, &req); err != nil {
		s.respondError(w, 400, "Invalid request body")
		return
	}
	if req.VerificationStatus != "verified" && req.VerificationStatus != "rejected" && req.VerificationStatus != "needs_review" {
		s.respondError(w, 400, "invalid verification_status")
		return
	}
	_, err = s.DB.Conn.ExecContext(r.Context(), `UPDATE generation_receipts SET verification_status=$1,user_confirmed=$2,updated_at=NOW() WHERE id=$3 AND user_id=$4`, req.VerificationStatus, req.UserConfirmed, id, user.ID)
	if err != nil {
		s.respondError(w, 500, "Failed to update generation receipt")
		return
	}
	s.respondJSON(w, 200, map[string]interface{}{"id": id, "updated": true})
}

var _ context.Context
