package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
)

type errorEnvelope struct {
	Error errorBody `json:"error"`
}
type errorBody struct{ Code, Message, RequestID string }

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	message := "The operation could not be completed."
	switch {
	case errors.Is(err, domain.ErrInvalid):
		status = http.StatusBadRequest
		message = err.Error()
	case errors.Is(err, domain.ErrUnauthorized):
		status = http.StatusUnauthorized
		message = "Authentication is required."
	case errors.Is(err, domain.ErrForbidden):
		status = http.StatusForbidden
		message = "The current role cannot perform this operation."
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
		message = "The requested resource was not found."
	case errors.Is(err, domain.ErrConflict):
		status = http.StatusConflict
		message = err.Error()
	case errors.Is(err, domain.ErrUnavailable):
		status = http.StatusServiceUnavailable
		message = "A dependency is temporarily unavailable."
	case errors.Is(err, r.Context().Err()):
		status = 499
		message = "The request was cancelled."
	}
	writeJSON(w, status, errorEnvelope{Error: errorBody{Code: domain.Classify(err), Message: message, RequestID: observability.RequestID(r.Context())}})
}
func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%w: invalid JSON body: %v", domain.ErrInvalid, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF { return fmt.Errorf("%w: multiple JSON values are not allowed", domain.ErrInvalid) }
	return nil
}
