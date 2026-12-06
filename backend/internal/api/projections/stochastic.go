package projections

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type stochasticRequest struct {
	Model     *types.FinancialModel           `json:"model,omitempty"`
	Overrides types.ModelOverrides            `json:"overrides,omitempty"`
	Settings  types.ProjectionRuntimeSettings `json:"settings"`
	Config    types.StochasticConfig          `json:"config"`
}

// stochasticSSE streams StochasticProgress events over SSE.
const (
	sseRetryMs           = 3000
	sseHeartbeatInterval = 15 * time.Second
)

// ---- Shared SSE stream helpers ----

// sseEventWriter serializes SSE event writes for one stream.
type sseEventWriter func(id, name string, payload any) error

// newSSEEventWriter builds the single mutex-guarded event writer for a
// stream. The heartbeat goroutine and the event loop run on different
// goroutines and their bytes must never interleave mid-event.
func newSSEEventWriter(w io.Writer, flusher http.Flusher, writeMu *sync.Mutex) sseEventWriter {
	return func(id, name string, payload any) error {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", id, name, encoded); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
}

// startSSEHeartbeat keeps idle proxies/NAT from killing long batches between
// progress flushes. It stops when done closes or a write fails.
func startSSEHeartbeat(w io.Writer, flusher http.Flusher, writeMu *sync.Mutex, done chan struct{}) {
	go func() {
		ticker := time.NewTicker(sseHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				writeMu.Lock()
				_, err := fmt.Fprintf(w, ": heartbeat\n\n")
				if err == nil {
					flusher.Flush()
				}
				writeMu.Unlock()
				if err != nil {
					return
				}
			}
		}
	}()
}

// stochasticStream commits stream headers only after the stream is writable.
func stochasticStream(heartbeat bool, serve func(context.Context, sseEventWriter)) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(ctx huma.Context) {
		writer := ctx.BodyWriter()
		flusher, ok := writer.(http.Flusher)
		if !ok {
			ctx.SetHeader("Content-Type", "text/plain; charset=utf-8")
			ctx.SetStatus(http.StatusInternalServerError)
			_, _ = io.WriteString(writer, "streaming unsupported\n")
			return
		}
		ctx.SetHeader("Content-Type", "text/event-stream")
		ctx.SetHeader("Cache-Control", "no-store")
		ctx.SetStatus(http.StatusOK)
		flusher.Flush()
		if _, err := fmt.Fprintf(writer, "retry: %d\n\n", sseRetryMs); err == nil {
			flusher.Flush()
		}

		var writeMu sync.Mutex
		if heartbeat {
			heartbeatDone := make(chan struct{})
			defer close(heartbeatDone)
			startSSEHeartbeat(writer, flusher, &writeMu, heartbeatDone)
		}
		serve(ctx.Context(), newSSEEventWriter(writer, flusher, &writeMu))
	}}
}

// stochasticProgressPayload builds the cumulative progress/partial payload:
// every partial is a cumulative snapshot, so it supersedes the previous one.
func stochasticProgressPayload(progress types.StochasticProgress, partial *types.StochasticProjectionResult) (string, map[string]any) {
	payload := map[string]any{"progress": progress}
	eventName := "progress"
	if partial != nil {
		eventName = "partial"
		payload["partial"] = partial
	}
	return eventName, payload
}

// writeStochasticProgress streams one progress/partial event. A broken stream
// only detaches that stream; the shared run continues for the rest.
func writeStochasticProgress(writeEvent sseEventWriter, progress types.StochasticProgress, partial *types.StochasticProjectionResult) {
	eventName, payload := stochasticProgressPayload(progress, partial)
	if err := writeEvent(strconv.Itoa(progress.CompletedRuns), eventName, payload); err != nil {
		log.Printf("stochastic sse: %s write failed: %v", eventName, err)
	}
}

// sharedRunKey identifies one seeded computation by its exact request
// content. Identical bodies share one in-flight run; no hashes involved.
func (s *handler) sharedRunKey(descriptor any) string {
	encoded, err := json.Marshal(map[string]any{"resource": s.resourceID, "request": descriptor})
	if err != nil {
		panic(fmt.Sprintf("shared run key marshal: %v", err))
	}
	return string(encoded)
}

// stochasticSharedRunKey keys a seeded run on the resolved model, the
// normalized settings, and the selected evaluation tables. The raw settings
// cannot key the run directly: omitempty marshals an absent selection and
// an empty one identically, so "evaluate everything" and "evaluate nothing"
// would collide. Keying on the canonical JSON of the tables resolved from
// the model keeps them apart, while a selection naming every saved
// instance keys exactly like no selection at all.
func (s *handler) stochasticSharedRunKey(model *types.FinancialModel, settings types.ProjectionRuntimeSettings, overrides types.ModelOverrides, config types.StochasticConfig) (string, error) {
	selected := domain.SelectedModelEvaluations(model, &settings)
	evalJSON, err := canonicalEvalJSON(&selected)
	if err != nil {
		return "", err
	}
	keySettings := settings
	keySettings.EvaluationIDs = nil
	return s.sharedRunKey(map[string]any{
		"model":       model,
		"overrides":   overrides,
		"settings":    keySettings,
		"evaluations": evalJSON,
		"config": map[string]any{
			"runCount": config.RunCount,
			"seed":     config.Seed,
		},
	}), nil
}

func (s *handler) stochasticSSE(_ context.Context, input *struct{ Body stochasticRequest }) (*huma.StreamResponse, error) {
	body := input.Body
	body.Config = domain.NormalizeStochasticConfig(body.Config)
	model, err := s.resolveModel(body.Model)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	useSavedRange := savedProjectionEligible(body.Model, body.Overrides)

	// Unseeded results are fresh random draws: they cancel on disconnect
	// and are never shared or stored.
	if body.Config.Seed == nil {
		return stochasticStream(true, func(ctx context.Context, writeEvent sseEventWriter) {
			s.serveStochasticInline(ctx, writeEvent, model, body.Settings, body.Overrides, body.Config)
		}), nil
	}
	if useSavedRange {
		if result, served, err := s.readStochastic(model, &body.Settings, body.Config); err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		} else if served {
			return stochasticStream(false, func(_ context.Context, writeEvent sseEventWriter) {
				if err := writeEvent("done", "result", map[string]any{"result": result}); err != nil {
					log.Printf("stochastic sse: stored result write failed: %v", err)
				}
			}), nil
		}
	}
	resultKey, err := s.stochasticSharedRunKey(model, body.Settings, body.Overrides, body.Config)
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return stochasticStream(true, func(ctx context.Context, writeEvent sseEventWriter) {
		run, owner := getOrStartSharedRun(resultKey)
		if owner {
			// The computation is detached from the request context: this
			// stream dropping must never cancel the shared run.
			computeCtx := context.WithoutCancel(ctx)
			go func() {
				var result *types.StochasticProjectionResult
				var runErr error
				if useSavedRange {
					result, runErr = s.buildStochastic(model, &body.Settings, body.Config)
					if runErr != nil {
						log.Printf("stochastic saved build failed, computing directly: %v", runErr)
					}
				}
				if !useSavedRange || runErr != nil {
					// Canonical build refused (for example, stale state or a
					// non-canonical config): compute the supplied inputs inline
					// inside the shared run so attachers still converge.
					progressCallback := func(progress types.StochasticProgress, partial *types.StochasticProjectionResult) {
						run.publish(stochasticStreamEvent{progress: progress, partial: partial})
					}
					result, runErr = domain.StochasticProjection(computeCtx, model, &body.Settings, body.Overrides, body.Config, progressCallback)
				}
				run.finish(resultKey, result, runErr)
				if runErr != nil {
					log.Printf("stochastic finish status=error error=%v", runErr)
				} else {
					log.Printf("stochastic finish status=ok runs=%d", body.Config.RunCount)
				}
			}()
		}

		ch, snapshot, hasSnapshot, finished := run.subscribe()
		if finished {
			log.Printf("stochastic attach outcome=finished")
			s.writeSharedRunOutcome(writeEvent, run)
			return
		}
		defer run.unsubscribe(ch)
		completedRuns := 0
		if hasSnapshot {
			completedRuns = snapshot.progress.CompletedRuns
			log.Printf("stochastic attach outcome=resume completedRuns=%d", completedRuns)
			writeStochasticProgress(writeEvent, snapshot.progress, snapshot.partial)
		} else {
			log.Printf("stochastic attach outcome=resume completedRuns=0")
		}
		for {
			select {
			case event := <-ch:
				completedRuns = event.progress.CompletedRuns
				writeStochasticProgress(writeEvent, event.progress, event.partial)
			case <-run.done:
				s.writeSharedRunOutcome(writeEvent, run)
				return
			case <-ctx.Done():
				// Detach only; the shared run continues for others. The
				// completedRuns count shows how far this stream got.
				log.Printf("stochastic detach completedRuns=%d", completedRuns)
				return
			}
		}
	}), nil
}

// writeSharedRunOutcome streams the finished run's result or error event.
func (s *handler) writeSharedRunOutcome(writeEvent func(id, name string, payload any) error, run *sharedStochasticRun) {
	result, runErr := run.outcome()
	if runErr != nil {
		if err := writeEvent("error", "error", map[string]any{"error": runErr.Error()}); err != nil {
			log.Printf("stochastic sse: error write failed: %v", err)
		}
		return
	}
	if err := writeEvent("done", "result", map[string]any{"result": result}); err != nil {
		log.Printf("stochastic sse: result write failed: %v", err)
	}
}

// serveStochasticInline runs an unseeded computation tied to the request:
// fresh random draws cannot be shared or resumed, so the stream lives and
// dies with this connection.
func (s *handler) serveStochasticInline(
	ctx context.Context,
	writeEvent sseEventWriter,
	model *types.FinancialModel,
	settings types.ProjectionRuntimeSettings,
	overrides types.ModelOverrides,
	config types.StochasticConfig,
) {
	progressCallback := func(progress types.StochasticProgress, partial *types.StochasticProjectionResult) {
		writeStochasticProgress(writeEvent, progress, partial)
	}

	result, runErr := domain.StochasticProjection(ctx, model, &settings, overrides, config, progressCallback)
	if runErr != nil {
		if err := writeEvent("error", "error", map[string]any{"error": runErr.Error()}); err != nil {
			log.Printf("stochastic sse: error write failed: %v", err)
		}
		return
	}
	if err := writeEvent("done", "result", map[string]any{"result": result}); err != nil {
		log.Printf("stochastic sse: result write failed: %v", err)
	}
}
