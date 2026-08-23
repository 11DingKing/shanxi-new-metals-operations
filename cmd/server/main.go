package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/11DingKing/shanxi-new-metals-operations/internal/app"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/config"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/observability"
	"github.com/11DingKing/shanxi-new-metals-operations/internal/worker"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	logger := observability.NewLogger(cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	application, err := app.Build(ctx, cfg, logger)
	if err != nil {
		return err
	}
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	group := &worker.Group{}
	application.RunWorkers(workerCtx, group)
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "address", cfg.HTTPAddress)
		serverErr <- application.HTTP.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			cancelWorkers()
			group.Wait()
			application.Store.Close()
			return err
		}
	}
	cancelWorkers()
	group.Wait()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return application.Close(shutdownCtx)
}
func healthcheck(args []string) error {
	url := "http://127.0.0.1:8080/health/ready"
	if len(args) > 0 {
		url = args[0]
	}
	client := http.Client{Timeout: 2 * time.Second}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint returned %s", response.Status)
	}
	return nil
}
