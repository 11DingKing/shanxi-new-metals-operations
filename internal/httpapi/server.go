package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/pagination"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/service"
	storesqlite "github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
)

type HealthStore interface {
	Ping(context.Context) error
	Counts(context.Context) (map[string]int64, error)
}
type Server struct {
	health     HealthStore
	auth       *service.AuthService
	lots       *service.LotService
	runs       *service.RunService
	quality    *service.QualityService
	trace      *service.TraceService
	middleware *Middleware
	logger     *slog.Logger
}

func New(health HealthStore, auth *service.AuthService, lots *service.LotService, runs *service.RunService, quality *service.QualityService, trace *service.TraceService, middleware *Middleware, logger *slog.Logger) (*Server, error) {
	if health == nil || auth == nil || lots == nil || runs == nil || quality == nil || trace == nil || middleware == nil {
		return nil, fmt.Errorf("http dependencies are required")
	}
	return &Server{health: health, auth: auth, lots: lots, runs: runs, quality: quality, trace: trace, middleware: middleware, logger: logger}, nil
}
func (s *Server) Handler() http.Handler {
	root := http.NewServeMux()
	root.HandleFunc("GET /health/live", s.live)
	root.HandleFunc("GET /health/ready", s.ready)
	root.HandleFunc("POST /api/v1/sessions", s.login)
	secured := http.NewServeMux()
	secured.HandleFunc("DELETE /api/v1/sessions/current", s.logout)
	secured.HandleFunc("POST /api/v1/sessions/current/rotate", s.rotate)
	secured.HandleFunc("POST /api/v1/lots", s.registerLot)
	secured.HandleFunc("GET /api/v1/lots", s.listLots)
	secured.HandleFunc("GET /api/v1/lots/{id}", s.getLot)
	secured.HandleFunc("POST /api/v1/runs", s.planRun)
	secured.HandleFunc("POST /api/v1/runs/{id}/transitions", s.transitionRun)
	secured.HandleFunc("POST /api/v1/runs/{id}/complete", s.completeRun)
	secured.HandleFunc("POST /api/v1/quality/samples", s.collectSample)
	secured.HandleFunc("POST /api/v1/quality/samples/{id}/results", s.recordResult)
	secured.HandleFunc("POST /api/v1/quality/samples/{id}/finalize", s.finalizeSample)
	secured.HandleFunc("GET /api/v1/trace/{lot_id}", s.resolveTrace)
	root.Handle("/api/", s.middleware.RequireAuth(secured))
	return s.middleware.Wrap(root)
}
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "alive", "time": time.Now().UTC()})
}
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.health.Ping(ctx); err != nil {
		writeError(w, r, fmt.Errorf("%w: database readiness: %v", domain.ErrUnavailable, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input service.LoginInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.auth.Login(r.Context(), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	p, _ := Principal(r.Context())
	if err := s.auth.Logout(r.Context(), p); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) rotate(w http.ResponseWriter, r *http.Request) {
	header := r.Header.Get("Authorization")
	_, token, _ := strings.Cut(header, " ")
	result, err := s.auth.Rotate(r.Context(), token)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
func (s *Server) registerLot(w http.ResponseWriter, r *http.Request) {
	var input service.RegisterLotInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	p, _ := Principal(r.Context())
	lot, err := s.lots.Register(r.Context(), p, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, lot)
}
func (s *Server) getLot(w http.ResponseWriter, r *http.Request) {
	p, _ := Principal(r.Context())
	lot, err := s.lots.Get(r.Context(), p, r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lot)
}
func (s *Server) listLots(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	p, _ := Principal(r.Context())
	page, err := s.lots.List(r.Context(), p, storesqlite.LotFilter{FacilityID: r.URL.Query().Get("facility_id"), Status: r.URL.Query().Get("status"), MaterialType: r.URL.Query().Get("material_type"), Search: r.URL.Query().Get("search"), Page: pagination.Request{Cursor: r.URL.Query().Get("cursor"), Limit: limit, Sort: "created_at", Descending: true}})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
func (s *Server) planRun(w http.ResponseWriter, r *http.Request) {
	var input service.PlanRunInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	p, _ := Principal(r.Context())
	run, err := s.runs.Plan(r.Context(), p, input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}
func (s *Server) transitionRun(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	p, _ := Principal(r.Context())
	run, err := s.runs.Transition(r.Context(), p, r.PathValue("id"), input.Status)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}
func (s *Server) completeRun(w http.ResponseWriter, r *http.Request) {
	var input service.CompleteRunInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	p, _ := Principal(r.Context())
	lot, err := s.runs.Complete(r.Context(), p, r.PathValue("id"), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, lot)
}
func (s *Server) collectSample(w http.ResponseWriter, r *http.Request) {
	var input struct{ LotID, SampleCode, SpecificationCode string }
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	p, _ := Principal(r.Context())
	sample, err := s.quality.Collect(r.Context(), p, input.LotID, input.SampleCode, input.SpecificationCode)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, sample)
}
func (s *Server) recordResult(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Metric                               string
		ValueMicrounits                      int64
		MinimumMicrounits, MaximumMicrounits *int64
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	p, _ := Principal(r.Context())
	result, err := s.quality.RecordResult(r.Context(), p, r.PathValue("id"), input.Metric, input.ValueMicrounits, input.MinimumMicrounits, input.MaximumMicrounits)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
func (s *Server) finalizeSample(w http.ResponseWriter, r *http.Request) {
	p, _ := Principal(r.Context())
	if err := s.quality.Finalize(r.Context(), p, r.PathValue("id")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) resolveTrace(w http.ResponseWriter, r *http.Request) {
	depth, _ := strconv.Atoi(r.URL.Query().Get("depth"))
	if depth == 0 {
		depth = 12
	}
	p, _ := Principal(r.Context())
	trace, err := s.trace.Resolve(r.Context(), p, r.PathValue("lot_id"), depth)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, trace)
}
