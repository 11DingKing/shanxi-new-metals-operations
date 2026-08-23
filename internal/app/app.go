package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/clock"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/config"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/domain"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/httpapi"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/idgen"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/service"
	storesqlite "github.com/11DingKing/shanxi-new-metals-operations/internal/storage/sqlite"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/worker"
)

type App struct {
	Store   *storesqlite.Store
	HTTP    *http.Server
	workers []*worker.Runner
	logger  *slog.Logger
}

func Build(ctx context.Context, cfg config.Config, logger *slog.Logger) (*App, error) {
	store, err := storesqlite.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*App, error) { store.Close(); return nil, err }
	ids := idgen.Random{}
	current := clock.Real{}
	if err := store.EnsureFacility(ctx, "fac_shanxi_chain", "SX-NM-01", "Shanxi New Metals Integrated Works", "integrated_metallurgy", "Asia/Shanghai", current.Now()); err != nil {
		return fail(err)
	}
	auth, err := service.NewAuth(store, ids, current, cfg.SessionTTL)
	if err != nil {
		return fail(err)
	}
	if err := auth.Bootstrap(ctx, cfg.BootstrapUsername, cfg.BootstrapPassword, cfg.BootstrapDisplayName, domain.RoleQualityEngineer); err != nil {
		return fail(fmt.Errorf("bootstrap operator: %w", err))
	}
	lots, err := service.NewLots(store, ids, current)
	if err != nil {
		return fail(err)
	}
	runs, err := service.NewRuns(store, ids, current, cfg.WorkerMaxAttempts)
	if err != nil {
		return fail(err)
	}
	quality, err := service.NewQuality(store, ids, current, cfg.WorkerMaxAttempts)
	if err != nil {
		return fail(err)
	}
	trace, err := service.NewTrace(store)
	if err != nil {
		return fail(err)
	}
	middleware := httpapi.NewMiddleware(logger, ids, auth.Authenticate)
	api, err := httpapi.New(store, auth, lots, runs, quality, trace, middleware, logger)
	if err != nil {
		return fail(err)
	}
	handlers := map[string]worker.Handler{"quality.release": worker.QualityReleaseHandler(store), "genealogy.project": worker.GenealogyHandler(store)}
	runner, err := worker.New(store, handlers, logger, "operations-worker-1", []string{"quality.release", "genealogy.project"}, cfg.WorkerPollInterval, cfg.WorkerLeaseDuration, cfg.WorkerMaxAttempts)
	if err != nil {
		return fail(err)
	}
	server := &http.Server{Addr: cfg.HTTPAddress, Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second}
	return &App{Store: store, HTTP: server, workers: []*worker.Runner{runner}, logger: logger}, nil
}
func (a *App) RunWorkers(ctx context.Context, group *worker.Group) {
	for _, runner := range a.workers {
		current := runner
		group.Go(func() { current.Run(ctx) })
	}
}
func (a *App) Close(ctx context.Context) error {
	shutdownErr := a.HTTP.Shutdown(ctx)
	storeErr := a.Store.Close()
	if shutdownErr != nil {
		return shutdownErr
	}
	return storeErr
}
