// Command server runs the net-worth-estimator backend.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/categorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/identity"
	"github.com/simhozebs/net-worth-estimator/backend/internal/obs"
	"github.com/simhozebs/net-worth-estimator/backend/internal/origin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// bootFatalf logs one structured line and exits non-zero. Boot failures exit
// before serving; request-path errors never use this.
func bootFatalf(message string, err error) {
	slog.Error(message, "error", err)
	os.Exit(1)
}

// parseReadOnly reports whether the server must reject canonical model
// writes. Unset or unrecognized values mean writable (dev default).
func parseReadOnly(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func main() {
	obs.Init(os.Getenv)
	port := 8787
	if parsed, err := strconv.Atoi(envOr("PORT", "8787")); err == nil && parsed > 0 {
		port = parsed
	}
	host := envOr("HOST", "127.0.0.1")
	dbPath := strings.TrimSpace(os.Getenv("NET_WORTH_ESTIMATOR_DB"))
	if dbPath == "" {
		bootFatalf("configure persistent storage: NET_WORTH_ESTIMATOR_DB is required", errors.New("NET_WORTH_ESTIMATOR_DB is not set"))
	}
	allowedOrigins, err := origin.ParseAllowedOrigins(os.Getenv("NET_WORTH_ESTIMATOR_ALLOWED_ORIGINS"))
	if err != nil {
		bootFatalf("configure allowed origins", err)
	}
	readOnly := parseReadOnly(os.Getenv("NET_WORTH_ESTIMATOR_READ_ONLY"))
	receiptSource, err := configureReceiptSource(os.Getenv("NET_WORTH_ESTIMATOR_RECEIPT_SOURCE"))
	if err != nil {
		bootFatalf("configure receipt extraction", err)
	}
	identityConfig, err := identity.FromEnv(os.Getenv)
	if err != nil {
		bootFatalf("configure identity", err)
	}
	database, err := sqlite.OpenDatabase(dbPath)
	if err != nil {
		bootFatalf("open store", err)
	}
	defer database.Close()
	assetService, closeAssets, err := configureAssetService(dbPath, os.Getenv)
	if err != nil {
		bootFatalf("configure catalog assets", err)
	}
	defer closeAssets()
	stopBlobCleanup := database.StartBlobCleanup(context.Background(), func(err error) { slog.Error("blob cleanup", "error", err) })
	defer stopBlobCleanup()
	analysisRunner, err := analysis.NewRunner(database, analysis.Definitions()...)
	if err != nil {
		bootFatalf("configure analyses", err)
	}
	stopAnalyses := analysisRunner.Start(context.Background(), 15*time.Second, func(error) { slog.Warn("background analysis temporarily unavailable") })
	defer stopAnalyses()
	categoryWorker, err := categorization.NewWorker(database, categorization.NewClassifierFromEnv(os.Getenv))
	if err != nil {
		bootFatalf("configure categorization", err)
	}
	stopCategories := categoryWorker.Start(context.Background(), 15*time.Second, func(error) { slog.Warn("background categorization temporarily unavailable") })
	defer stopCategories()

	resources, err := resourceConfigFromEnv(os.Getenv)
	if err != nil {
		bootFatalf("configure user resources", err)
	}
	syncManager, err := newSyncManager(database, os.Getenv)
	if err != nil {
		bootFatalf("configure SimpleFIN manager", err)
	}
	syncStop := startSyncScheduler(syncManager)
	defer syncStop()

	gmailFrontendBaseURLValue, err := gmailFrontendBaseURL(
		os.Getenv("NET_WORTH_ESTIMATOR_PUBLIC_URL"),
		os.Getenv("NET_WORTH_ESTIMATOR_FRONTEND_PATH"),
	)
	if err != nil {
		bootFatalf("configure Gmail frontend return", err)
	}

	apiConfig := api.Config{
		ReceiptSource:        receiptSource,
		AllowedOrigins:       allowedOrigins,
		ReadOnly:             readOnly,
		GmailService:         configureGmail(gmailFrontendBaseURLValue),
		GmailFrontendBaseURL: gmailFrontendBaseURLValue,
		AssetService:         assetService,
	}
	handler, closeResources, err := resourceHandler(context.Background(), database, resources, identityConfig, apiConfig, syncManager)
	if err != nil {
		bootFatalf("configure resource access", err)
	}
	defer closeResources()
	handler, err = deploymentHandler(handler, database, identityConfig, os.Getenv("NET_WORTH_ESTIMATOR_PROXY_SECRET"))
	if err != nil {
		bootFatalf("configure deployment ingress", err)
	}
	handler = obs.Recovery(handler)
	handler = obs.RequestLogger(handler)
	server := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", host, port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      0, // SSE stochastic streams write for the run duration
		IdleTimeout:       120 * time.Second,
	}

	shutdownComplete := make(chan struct{})
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			slog.Error("graceful shutdown", "error", err)
		}
		close(shutdownComplete)
	}()

	slog.Info("server listening", "addr", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		bootFatalf("server", err)
	}
	<-shutdownComplete
}
