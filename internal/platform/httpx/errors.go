package httpx

import (
	"context"
	"errors"
	"net/http"
)

type Kind string

const (
	EmailTaken   Kind = "EMAIL_ALREADY_REGISTERED"
	Disabled     Kind = "ACCOUNT_DISABLED"
	Revoked      Kind = "SESSION_REVOKED"
	Reuse        Kind = "REFRESH_TOKEN_REUSED"
	Refresh      Kind = "INVALID_REFRESH_TOKEN"
	Expired      Kind = "TOKEN_EXPIRED"
	Token        Kind = "INVALID_TOKEN"
	Credentials  Kind = "INVALID_CREDENTIALS"
	AuthRequired Kind = "AUTH_REQUIRED"
	Reused       Kind = "IDEMPOTENCY_KEY_REUSED"
	Invalid      Kind = "INVALID_REQUEST"
	Validation   Kind = "VALIDATION_FAILED"
	Media        Kind = "UNSUPPORTED_MEDIA_TYPE"
	Large        Kind = "REQUEST_TOO_LARGE"
	Unauthorized Kind = "UNAUTHORIZED"
	Forbidden    Kind = "FORBIDDEN"
	Missing      Kind = "NOT_FOUND"
	Method       Kind = "METHOD_NOT_ALLOWED"
	Conflict     Kind = "CONFLICT"
	Limited      Kind = "RATE_LIMITED"
	Funds        Kind = "INSUFFICIENT_FUNDS"
	Unavailable  Kind = "SERVICE_UNAVAILABLE"
	Timeout      Kind = "REQUEST_TIMEOUT"
	Internal     Kind = "INTERNAL_ERROR"
	Uncertain    Kind = "COMMIT_UNKNOWN"
)

type problem struct {
	status  int
	message string
}

const TransactionConflict Kind = "TRANSACTION_CONFLICT"

func Known(k Kind) bool { _, ok := catalog[k]; return ok }

var catalog = map[Kind]problem{
	TransactionConflict: {409, "Concurrent transaction conflict."},
	EmailTaken:          {409, "Email already registered."},
	Disabled:            {403, "Account disabled."},
	Revoked:             {401, "Session is no longer active."},
	Reuse:               {401, "Session revoked. Sign in again."},
	Refresh:             {401, "Invalid refresh token."},
	Expired:             {401, "Access token expired."},
	Token:               {401, "Invalid access token."},
	Credentials:         {401, "Invalid email or password."},
	AuthRequired:        {401, "Bearer authentication required."},
	Reused:              {409, "This key was used for a different request."},
	Invalid:             {400, "The request is invalid."},
	Validation:          {422, "Validation failed."},
	Media:               {415, "Expected application/json."},
	Large:               {413, "The request body is too large."},
	Unauthorized:        {401, "Authentication is required."},
	Forbidden:           {403, "Access is denied."},
	Missing:             {404, "Resource not found."},
	Method:              {405, "Method not allowed."},
	Conflict:            {409, "The operation conflicts with existing state."},
	Limited:             {429, "Too many requests."},
	Funds:               {422, "Insufficient funds."},
	Unavailable:         {503, "Service unavailable."},
	Timeout:             {504, "The request deadline expired."},
	Internal:            {500, "Internal server error."},
	Uncertain:           {500, "The transaction outcome is unknown. Verify its status before any further action."},
}

// InvalidField carries a field identifier, never the submitted value.
type InvalidField string

func (InvalidField) Error() string { return "invalid field" }

type Error struct {
	Kind  Kind
	Cause error
}

func (e *Error) Error() string { return catalog[e.Kind].message }
func (e *Error) Unwrap() error { return e.Cause }

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	kind := Internal
	var app *Error
	switch {
	case errors.As(err, &app):
		if _, ok := catalog[app.Kind]; ok {
			kind = app.Kind
		}
	case errors.Is(err, context.DeadlineExceeded):
		kind = Timeout
	}
	p := catalog[kind]
	body := map[string]any{"code": kind, "message": p.message, "request_id": RequestIDFrom(r.Context())}
	var field InvalidField
	if kind == Validation && errors.As(err, &field) {
		switch field {
		case "currency", "amount", "reference":
			body["fields"] = map[string]string{string(field): "Invalid value."}
		}
	}
	WriteJSON(w, r, p.status, map[string]any{"error": body})
}
