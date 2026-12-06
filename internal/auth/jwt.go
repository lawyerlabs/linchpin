package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims represents the JWT claims
type Claims struct {
	UserID      string            `json:"user_id"`
	Email       string            `json:"email"`
	TenantID    string            `json:"tenant_id,omitempty"`
	Role        string            `json:"role,omitempty"`
	TokenKind   string            `json:"token_kind,omitempty"`
	TaskID      string            `json:"task_id,omitempty"`
	AgentReview *AgentReviewRoute `json:"agent_review,omitempty"`
	jwt.RegisteredClaims
}

// AgentReviewRoute is supplied by the validated run, so a runner cannot choose its own approval workflow.
type AgentReviewRoute struct {
	ReviewColumnID   string `json:"review_column_id"`
	ApprovedColumnID string `json:"approved_column_id"`
	ChangesColumnID  string `json:"changes_column_id"`
}

// RefreshClaims represents JWT claims for refresh tokens.
type RefreshClaims struct {
	TokenKind string `json:"token_kind,omitempty"`
	jwt.RegisteredClaims
}

// RoleAgent identifies a non-login workspace member.
const RoleAgent = "agent"

const (
	RunnerTokenPrefix = "oa_runner_"
	RunTokenPrefix    = "oa_run_"
)

const (
	TokenKindAccessToken  = "access_token"
	TokenKindRefreshToken = "refresh_token"
	TokenKindAPIToken     = "api_token"
	TokenKindAgentRun     = "agent_run"
	TokenKindAgentRunner  = "agent_runner"
)

// APITokenValidator validates non-JWT API tokens and maps them to auth claims.
type APITokenValidator interface {
	ValidateAPIToken(ctx context.Context, token string) (*Claims, error)
}

// TokenService handles JWT token operations
type TokenService struct {
	secretKey           []byte
	accessExpiry        time.Duration
	refreshExpiry       time.Duration
	apiTokenValidator   APITokenValidator
	agentTokenValidator APITokenValidator
}

// NewTokenService creates a new token service
func NewTokenService(secretKey string, accessExpiry, refreshExpiry time.Duration) *TokenService {
	return &TokenService{
		secretKey:     []byte(secretKey),
		accessExpiry:  accessExpiry,
		refreshExpiry: refreshExpiry,
	}
}

// GenerateAccessToken generates a new access token
func (s *TokenService) GenerateAccessToken(userID, email, tenantID, role string) (string, error) {
	claims := &Claims{
		UserID:    userID,
		Email:     email,
		TenantID:  tenantID,
		Role:      role,
		TokenKind: TokenKindAccessToken,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(s.accessExpiry)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   userID,
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.secretKey)
}

// SetAPITokenValidator configures optional API token validation for bearer tokens.
func (s *TokenService) SetAPITokenValidator(validator APITokenValidator) {
	s.apiTokenValidator = validator
}

// SetAgentTokenValidator routes opaque runner and per-run secrets to the agent grant store.
func (s *TokenService) SetAgentTokenValidator(validator APITokenValidator) {
	s.agentTokenValidator = validator
}

// GenerateRefreshToken generates a new refresh token
func (s *TokenService) GenerateRefreshToken(userID string) (string, error) {
	return s.GenerateRefreshTokenWithID(userID, uuid.NewString())
}

// GenerateRefreshTokenWithID generates a refresh token with a specific token id.
func (s *TokenService) GenerateRefreshTokenWithID(userID, tokenID string) (string, error) {
	claims := &RefreshClaims{
		TokenKind: TokenKindRefreshToken,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(s.refreshExpiry)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ID:        tokenID,
			Subject:   userID,
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.secretKey)
}

// ValidateAccessToken validates an access token and returns the claims
func (s *TokenService) ValidateAccessToken(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return s.secretKey, nil
	})
	if err != nil {
		return nil, fmt.Errorf("parse token: %w", err)
	}

	return validateParsedAccessToken(token)
}

// ValidateRefreshToken validates a refresh token and returns the user ID
func (s *TokenService) ValidateRefreshToken(tokenString string) (string, error) {
	claims, err := s.ValidateRefreshTokenClaims(tokenString)
	if err != nil {
		return "", err
	}
	return claims.Subject, nil
}

// ValidateRefreshTokenClaims validates a refresh token and returns all refresh claims.
func (s *TokenService) ValidateRefreshTokenClaims(tokenString string) (*RefreshClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &RefreshClaims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return s.secretKey, nil
	})
	if err != nil {
		return nil, fmt.Errorf("parse token: %w", err)
	}

	return validateParsedRefreshToken(token)
}

func validateParsedAccessToken(token *jwt.Token) (*Claims, error) {
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}
	if claims.TokenKind != TokenKindAccessToken {
		return nil, fmt.Errorf("invalid token kind")
	}
	if claims.UserID == "" || claims.Subject == "" || claims.Subject != claims.UserID {
		return nil, fmt.Errorf("invalid token subject")
	}
	if claims.ExpiresAt == nil {
		return nil, fmt.Errorf("invalid token expiry")
	}
	return claims, nil
}

func validateParsedRefreshToken(token *jwt.Token) (*RefreshClaims, error) {
	claims, ok := token.Claims.(*RefreshClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}
	if claims.TokenKind != TokenKindRefreshToken {
		return nil, fmt.Errorf("invalid token kind")
	}
	if claims.Subject == "" || claims.ID == "" {
		return nil, fmt.Errorf("invalid token subject")
	}
	if claims.ExpiresAt == nil {
		return nil, fmt.Errorf("invalid token expiry")
	}
	return claims, nil
}

// HashRefreshToken returns the stable SHA-256 hex digest stored for a refresh token.
func HashRefreshToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Context key type
type contextKey string

const (
	// ClaimsContextKey is the context key for JWT claims
	ClaimsContextKey contextKey = "claims"
)

// GetClaims retrieves the JWT claims from the context
func GetClaims(ctx context.Context) (*Claims, bool) {
	claims, ok := ctx.Value(ClaimsContextKey).(*Claims)
	return claims, ok
}

// Middleware creates an authentication middleware
func (s *TokenService) Middleware(next http.Handler) http.Handler {
	return s.bearerMiddleware(next, "")
}

// AgentTaskMiddleware is mounted only on the isolated assigned-task routes.
func (s *TokenService) AgentTaskMiddleware(next http.Handler) http.Handler {
	return s.bearerMiddleware(next, TokenKindAgentRun)
}

// AgentRunnerMiddleware restricts queue operations to the runner identity.
func (s *TokenService) AgentRunnerMiddleware(next http.Handler) http.Handler {
	return s.bearerMiddleware(next, TokenKindAgentRunner)
}

func (s *TokenService) bearerMiddleware(next http.Handler, agentKind string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			http.Error(w, "Authorization header required", http.StatusUnauthorized)
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
			http.Error(w, "Invalid authorization header format", http.StatusUnauthorized)
			return
		}

		claims, err := s.ValidateAccessToken(parts[1])
		if strings.HasPrefix(parts[1], RunnerTokenPrefix) || strings.HasPrefix(parts[1], RunTokenPrefix) {
			if s.agentTokenValidator == nil {
				http.Error(w, "Invalid token", http.StatusUnauthorized)
				return
			}
			claims, err = s.agentTokenValidator.ValidateAPIToken(r.Context(), parts[1])
		} else if err != nil && s.apiTokenValidator != nil {
			claims, err = s.apiTokenValidator.ValidateAPIToken(r.Context(), parts[1])
		}
		if err != nil {
			http.Error(w, "Invalid token", http.StatusUnauthorized)
			return
		}

		if claims == nil {
			http.Error(w, "Invalid token", http.StatusUnauthorized)
			return
		}
		if agentKind != "" {
			wantTask := agentKind == TokenKindAgentRun
			hasTask := claims.TaskID != ""
			if claims.TokenKind != agentKind || claims.Role != RoleAgent || claims.UserID == "" || claims.TenantID == "" ||
				wantTask != hasTask {
				http.Error(w, "Agent credential outside route scope", http.StatusForbidden)
				return
			}
		} else if claims.Role == RoleAgent || claims.TokenKind == TokenKindAgentRun || claims.TokenKind == TokenKindAgentRunner {
			http.Error(w, "Agent credentials require agent routes", http.StatusForbidden)
			return
		}

		ctx := context.WithValue(r.Context(), ClaimsContextKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireTenant creates a middleware that requires a tenant to be selected
func RequireTenant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := GetClaims(r.Context())
		if !ok || claims.TenantID == "" {
			http.Error(w, "Tenant selection required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireRole creates a middleware that requires a specific role
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	roleSet := make(map[string]bool)
	for _, r := range roles {
		roleSet[r] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := GetClaims(r.Context())
			if !ok {
				http.Error(w, "Authentication required", http.StatusUnauthorized)
				return
			}

			if !roleSet[claims.Role] {
				http.Error(w, "Insufficient permissions", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// RequirePermission creates a middleware that checks for a specific permission
func RequirePermission(check func(role string) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := GetClaims(r.Context())
			if !ok {
				http.Error(w, "Authentication required", http.StatusUnauthorized)
				return
			}

			if !check(claims.Role) {
				http.Error(w, "Insufficient permissions", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// Permission check functions - these check if a role has a specific permission
// Uses tenant.GetRolePermissions internally

// CanManageUsers checks if the role can manage users
func CanManageUsers(role string) bool {
	return role == "owner" || role == "admin"
}

// CanManageSettings checks if the role can manage settings
func CanManageSettings(role string) bool {
	return role == "owner" || role == "admin"
}
