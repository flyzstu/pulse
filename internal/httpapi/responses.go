package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	Details   []ErrorField `json:"details,omitempty"`
	RequestID string       `json:"request_id"`
}

type ErrorField struct {
	Field  string `json:"field,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	requestID, ok := r.Context().Value(requestIDKey{}).(string)
	if !ok {
		requestID = uuid.NewString()
	}
	writeJSON(w, status, ErrorResponse{Error: ErrorDetail{
		Code: code, Message: message, RequestID: requestID,
	}})
}

type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
}
