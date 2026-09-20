package api

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"tayari-backend/internal/auth"
	"tayari-backend/internal/models"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// Auth Handlers
// -------------------------------------------------------------------

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		log.Printf("handleRegister: failed to decode request body: %v", err)
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	req.Email = strings.TrimSpace(req.Email)

	if req.Email == "" {
		s.respondError(w, http.StatusBadRequest, "Email is required")
		return
	}
	if _, err := mail.ParseAddress(req.Email); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid email format")
		return
	}

	if req.Password == "" {
		s.respondError(w, http.StatusBadRequest, "Password is required")
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		s.respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, err := s.Auth.Register(r.Context(), req.Email, req.Password)
	if err != nil {
		hash := sha256.Sum256([]byte(req.Email))
		emailHash := hex.EncodeToString(hash[:16])
		log.Printf("handleRegister: registration failed for hash:%s: %v", emailHash, err)
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique constraint") {
			s.respondError(w, http.StatusConflict, "User already exists")
		} else {
			s.respondError(w, http.StatusInternalServerError, "Registration failed")
		}
		return
	}

	s.respondJSON(w, http.StatusOK, user)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	token, err := s.Auth.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		s.respondError(w, http.StatusUnauthorized, "Invalid credentials")
		return
	}

	s.respondJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}
	s.respondJSON(w, http.StatusOK, user)
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			s.respondError(w, http.StatusUnauthorized, "Authorization header required")
			return
		}

		parts := strings.Fields(authHeader)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || len(parts[1]) > 8192 {
			s.respondError(w, http.StatusUnauthorized, "Invalid authorization header format")
			return
		}
		tokenStr := parts[1]
		if tokenStr == "" {
			s.respondError(w, http.StatusUnauthorized, "Token is required")
			return
		}

		var user *models.User
		var identity *auth.Identity
		var err error
		if verifier, ok := s.Auth.(auth.IdentityVerifier); ok {
			identity, err = verifier.VerifyIdentity(tokenStr)
			if identity != nil {
				user = identity.User
			}
		} else {
			user, err = s.Auth.VerifyToken(tokenStr)
			if user != nil {
				identity = &auth.Identity{UserID: user.ID, Email: user.Email, Method: auth.AuthMethodLegacy, User: user}
			}
		}
		if err != nil || user == nil {
			s.respondError(w, http.StatusUnauthorized, "Invalid token")
			return
		}

		ctx := auth.WithUserContext(r.Context(), user)
		if identity != nil {
			ctx = auth.WithIdentityContext(ctx, identity)
		}
		var tenantID uuid.UUID
		if tenant, ok := ctx.Value(contextKeyTenant).(*models.Tenant); ok && tenant != nil {
			tenantID = tenant.ID
		}
		requestID := requestTraceID(r)
		ctx = auth.WithAuthorizationContext(ctx, &auth.AuthorizationContext{
			Subject:   user.ID,
			TenantID:  tenantID,
			Roles:     append([]string(nil), identity.Roles...),
			RequestID: requestID,
			Epoch:     time.Now().Unix(),
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// handleChangePassword lets an authenticated self-hosted user change their
// password after re-proving the current one.
// PATCH /api/v1/account/password | /api/account/password
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(contextKeyUser).(*models.User)
	if !ok || user == nil {
		s.respondError(w, http.StatusUnauthorized, "User not found in context")
		return
	}

	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := DecodeAndValidate(r, &req); err != nil {
		s.respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.CurrentPassword == "" || req.NewPassword == "" {
		s.respondError(w, http.StatusBadRequest, "Current and new password are required")
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		s.respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.DB == nil || s.DB.Conn == nil {
		s.respondError(w, http.StatusInternalServerError, "Database unavailable")
		return
	}

	var currentHash string
	if err := s.DB.Conn.QueryRowContext(r.Context(),
		`SELECT encrypted_password FROM auth.users WHERE id = $1`, user.ID).Scan(&currentHash); err != nil {
		slog.Error("handleChangePassword: lookup failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to change password")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(req.CurrentPassword)); err != nil {
		// 400, not 401: client.ts's checkResponse() treats any 401 from the Go
		// gateway in self-hosted mode as "the session itself is invalid" and
		// force-signs the user out (see handleUnauthorized's comment) -- a
		// wrong *current* password is a form validation error, not an
		// expired/invalid session, and must not log the user out.
		s.respondError(w, http.StatusBadRequest, "Current password is incorrect")
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("handleChangePassword: bcrypt error", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to change password")
		return
	}
	if _, err := s.DB.Conn.ExecContext(r.Context(),
		`UPDATE auth.users SET encrypted_password=$1, updated_at=NOW() WHERE id=$2`,
		string(newHash), user.ID); err != nil {
		slog.Error("handleChangePassword: update failed", "error", err)
		s.respondError(w, http.StatusInternalServerError, "Failed to change password")
		return
	}

	s.respondJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "message": "Password changed successfully."})
}

// -------------------------------------------------------------------
