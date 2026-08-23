package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/httpapi"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
)

func TestMiddlewareAddsRequestIDAndRecoversPanic(t *testing.T) {
	middleware := httpapi.NewMiddleware(observability.NewLogger("error"), &idgen.Sequence{}, func(context.Context, string) (domain.Principal, error) { return domain.Principal{}, nil })
	handler := middleware.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Header().Get("X-Request-ID") == "" {
		t.Fatal("request id missing")
	}
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d", response.Code)
	}
	var envelope map[string]any
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if envelope["error"] == nil {
		t.Fatal("error envelope missing")
	}
}

func TestRequireAuthRejectsMissingAndAcceptsPrincipal(t *testing.T) {
	called := false
	middleware := httpapi.NewMiddleware(observability.NewLogger("error"), &idgen.Sequence{}, func(context.Context, string) (domain.Principal, error) {
		return domain.Principal{UserID: "u1", Role: domain.RoleOperator}, nil
	})
	protected := middleware.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		p, ok := httpapi.Principal(r.Context())
		if !ok || p.UserID != "u1" {
			t.Fatal("principal missing")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	missing := httptest.NewRecorder()
	protected.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/", nil))
	if missing.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth status=%d", missing.Code)
	}
	authorized := httptest.NewRequest(http.MethodGet, "/", nil)
	authorized.Header.Set("Authorization", "Bearer token")
	ok := httptest.NewRecorder()
	protected.ServeHTTP(ok, authorized)
	if ok.Code != http.StatusNoContent || !called {
		t.Fatalf("authorized status=%d called=%v", ok.Code, called)
	}
}
