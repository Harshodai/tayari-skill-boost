package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"tayari-backend/internal/config"
	"tayari-backend/internal/database"
	"tayari-backend/internal/models"
)

type learningLoopMockAuth struct {
	user *models.User
}

func (m *learningLoopMockAuth) VerifyToken(token string) (*models.User, error) {
	if token == "" || token == "invalid" {
		return nil, io.ErrUnexpectedEOF
	}
	return m.user, nil
}
func (m *learningLoopMockAuth) Login(context.Context, string, string) (string, error) {
	return "token", nil
}
func (m *learningLoopMockAuth) Register(context.Context, string, string) (*models.User, error) {
	return m.user, nil
}
func (m *learningLoopMockAuth) SocialLogin(http.ResponseWriter, *http.Request)    {}
func (m *learningLoopMockAuth) SocialCallback(http.ResponseWriter, *http.Request) {}

func newLearningLoopTestServer(t *testing.T) (*Server, *models.User, sqlmock.Sqlmock) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	uid := uuid.MustParse("33333333-4444-5555-6666-777777777777")
	user := &models.User{ID: uid, Email: "candidate_loop@example.com", Role: "user"}
	authMock := &learningLoopMockAuth{user: user}

	srv := NewServer(authMock, &config.Config{}, &database.DB{Conn: sqlDB})
	return srv, user, mock
}

func TestLearningLoop_Unauthorized(t *testing.T) {
	srv, _, _ := newLearningLoopTestServer(t)

	endpoints := []struct {
		method string
		path   string
	}{
		{"GET", "/api/v1/experiments"},
		{"POST", "/api/v1/experiments"},
		{"PATCH", "/api/v1/experiments/" + uuid.New().String()},
		{"GET", "/api/experiments"},
		{"POST", "/api/experiments"},
		{"PATCH", "/api/experiments/" + uuid.New().String()},
		{"POST", "/api/v1/activation-events"},
		{"GET", "/api/v1/activation-events"},
		{"POST", "/api/activation-events"},
		{"GET", "/api/activation-events"},
		{"POST", "/api/v1/generation-receipts"},
		{"GET", "/api/v1/generation-receipts"},
		{"PATCH", "/api/v1/generation-receipts/" + uuid.New().String()},
		{"POST", "/api/generation-receipts"},
		{"GET", "/api/generation-receipts"},
		{"PATCH", "/api/generation-receipts/" + uuid.New().String()},
	}

	for _, ep := range endpoints {
		req := httptest.NewRequest(ep.method, ep.path, nil)
		rec := httptest.NewRecorder()
		srv.Router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s expected 401, got %d", ep.method, ep.path, rec.Code)
		}
	}
}

func TestLearningLoop_Experiments_CreateAndList(t *testing.T) {
	srv, user, mock := newLearningLoopTestServer(t)

	// Validation error on empty title/hypothesis
	reqInvalid := httptest.NewRequest("POST", "/api/v1/experiments", bytes.NewReader([]byte(`{"title":"","hypothesis":""}`)))
	reqInvalid.Header.Set("Authorization", "Bearer valid")
	recInvalid := httptest.NewRecorder()
	srv.Router.ServeHTTP(recInvalid, reqInvalid)
	if recInvalid.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty fields, got %d", recInvalid.Code)
	}

	// Valid create
	expID := uuid.New()
	now := time.Now()
	mock.ExpectQuery(`INSERT INTO career_experiments`).
		WithArgs(user.ID, "Target Lead Role", "Tailoring increases response rate", "Staff Engineer", "3 responses", "tailored 5 resumes", "2 calls", "continue", "running").
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(expID, now, now))

	createPayload, _ := json.Marshal(map[string]interface{}{
		"title":        "Target Lead Role",
		"hypothesis":   "Tailoring increases response rate",
		"target_role":  "Staff Engineer",
		"signal":       "3 responses",
		"action_taken": "tailored 5 resumes",
		"result":       "2 calls",
		"decision":     "continue",
		"status":       "running",
	})
	reqValid := httptest.NewRequest("POST", "/api/v1/experiments", bytes.NewReader(createPayload))
	reqValid.Header.Set("Authorization", "Bearer valid")
	recValid := httptest.NewRecorder()
	srv.Router.ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusCreated {
		t.Fatalf("expected 201 on experiment create, got %d (body: %s)", recValid.Code, recValid.Body.String())
	}

	// List experiments
	mock.ExpectQuery(`SELECT id,title,hypothesis,COALESCE\(target_role,''`).
		WithArgs(user.ID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "title", "hypothesis", "target_role", "signal", "action_taken", "result", "decision", "status", "started_at", "completed_at", "created_at", "updated_at",
		}).AddRow(expID, "Target Lead Role", "Tailoring increases response rate", "Staff Engineer", "3 responses", "tailored 5 resumes", "2 calls", "continue", "running", now, nil, now, now))

	reqList := httptest.NewRequest("GET", "/api/experiments", nil)
	reqList.Header.Set("Authorization", "Bearer valid")
	recList := httptest.NewRecorder()
	srv.Router.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200 on experiment list, got %d", recList.Code)
	}

	var listResp struct {
		Experiments []map[string]interface{} `json:"experiments"`
	}
	if err := json.Unmarshal(recList.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("failed to decode list response: %v", err)
	}
	if len(listResp.Experiments) != 1 {
		t.Fatalf("expected 1 experiment, got %d", len(listResp.Experiments))
	}
}

func TestLearningLoop_ActivationEvents_RecordAndList(t *testing.T) {
	srv, user, mock := newLearningLoopTestServer(t)

	// Validation error on empty event_name
	reqInvalid := httptest.NewRequest("POST", "/api/v1/activation-events", bytes.NewReader([]byte(`{"event_name":""}`)))
	reqInvalid.Header.Set("Authorization", "Bearer valid")
	recInvalid := httptest.NewRecorder()
	srv.Router.ServeHTTP(recInvalid, reqInvalid)
	if recInvalid.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty event_name, got %d", recInvalid.Code)
	}

	// Valid event
	evtID := uuid.New()
	mock.ExpectQuery(`INSERT INTO activation_events`).
		WithArgs(user.ID, "first_tailor", "sess-123", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(evtID))

	payload, _ := json.Marshal(map[string]interface{}{
		"event_name": "first_tailor",
		"session_id": "sess-123",
		"metadata":   map[string]interface{}{"artifact_type": "cover_letter"},
	})
	reqValid := httptest.NewRequest("POST", "/api/v1/activation-events", bytes.NewReader(payload))
	reqValid.Header.Set("Authorization", "Bearer valid")
	recValid := httptest.NewRecorder()
	srv.Router.ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", recValid.Code, recValid.Body.String())
	}

	// List activation events
	mock.ExpectQuery(`SELECT id,event_name,session_id,metadata,occurred_at FROM activation_events`).
		WithArgs(user.ID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "event_name", "session_id", "metadata", "occurred_at"}).
			AddRow(evtID, "first_tailor", "sess-123", []byte(`{"artifact_type":"cover_letter"}`), time.Now()))

	reqList := httptest.NewRequest("GET", "/api/activation-events", nil)
	reqList.Header.Set("Authorization", "Bearer valid")
	recList := httptest.NewRecorder()
	srv.Router.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recList.Code)
	}
}

func TestLearningLoop_GenerationReceipts_Flow(t *testing.T) {
	srv, user, mock := newLearningLoopTestServer(t)

	// Validation error on bad artifact_type
	reqInvalid := httptest.NewRequest("POST", "/api/v1/generation-receipts", bytes.NewReader([]byte(`{"artifact_type":"unknown"}`)))
	reqInvalid.Header.Set("Authorization", "Bearer valid")
	recInvalid := httptest.NewRecorder()
	srv.Router.ServeHTTP(recInvalid, reqInvalid)
	if recInvalid.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid artifact_type, got %d", recInvalid.Code)
	}

	// Create valid receipt
	rcptID := uuid.New()
	now := time.Now()
	mock.ExpectQuery(`INSERT INTO generation_receipts`).
		WithArgs(user.ID, "cover_letter", "art-1", "Lead Engineer", "Stripe", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "needs_review", false).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(rcptID, now))

	payload, _ := json.Marshal(map[string]interface{}{
		"artifact_type":       "cover_letter",
		"artifact_id":         "art-1",
		"target_role":         "Lead Engineer",
		"company_name":        "Stripe",
		"requirements":       []string{"go", "distributed systems"},
		"evidence":           []string{"go"},
		"gaps":               []string{"distributed systems"},
		"verification_status": "needs_review",
		"user_confirmed":      false,
	})
	reqValid := httptest.NewRequest("POST", "/api/v1/generation-receipts", bytes.NewReader(payload))
	reqValid.Header.Set("Authorization", "Bearer valid")
	recValid := httptest.NewRecorder()
	srv.Router.ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", recValid.Code, recValid.Body.String())
	}

	// Update receipt to verified
	mock.ExpectExec(`UPDATE generation_receipts SET verification_status=\$1,user_confirmed=\$2,updated_at=NOW\(\) WHERE id=\$3 AND user_id=\$4`).
		WithArgs("verified", true, rcptID, user.ID).
		WillReturnResult(sqlmock.NewResult(1, 1))

	updatePayload, _ := json.Marshal(map[string]interface{}{
		"verification_status": "verified",
		"user_confirmed":      true,
	})
	reqUpdate := httptest.NewRequest("PATCH", "/api/v1/generation-receipts/"+rcptID.String(), bytes.NewReader(updatePayload))
	reqUpdate.Header.Set("Authorization", "Bearer valid")
	recUpdate := httptest.NewRecorder()
	srv.Router.ServeHTTP(recUpdate, reqUpdate)
	if recUpdate.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recUpdate.Code, recUpdate.Body.String())
	}
}
