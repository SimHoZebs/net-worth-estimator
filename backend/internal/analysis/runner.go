// Package analysis runs versioned inferences over saved bank evidence. It has
// no dependency on sync, simulation, or financial-model write operations.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/judgment"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type Definition interface {
	Type() string
	Version() string
	Analyze(context.Context, types.AnalysisSnapshot) ([]types.AnalysisDetection, error)
}

// MatchesVersion checks algorithm compatibility on passive read paths. A
// learning definition may include a scoring revision in its claimed version;
// refreshing that revision belongs to the worker, not an API read.
func MatchesVersion(definition Definition, version string) bool {
	if matcher, ok := definition.(interface{ MatchesVersion(string) bool }); ok {
		return matcher.MatchesVersion(version)
	}
	return version == definition.Version()
}

// Definitions is the composition point for built-in analyses. Definitions share
// a lifecycle, not a classification switch or financial-model mutation path.
func Definitions() []Definition {
	return []Definition{BNPL{}, CardKind{}, ClosingDay{}, Recurring{}, Transfer{}, defaultPaymentPatterns()}
}

type Database interface {
	ListAnalysisUsers() ([]string, error)
	AnalysisUser(string) (store.AnalysisStore, error)
}

type Runner struct {
	database    Database
	definitions []Definition
}

func NewRunner(database Database, definitions ...Definition) (*Runner, error) {
	if database == nil {
		return nil, fmt.Errorf("analysis requires a database")
	}
	seen := map[string]bool{}
	for _, definition := range definitions {
		if definition == nil || definition.Type() == "" || definition.Version() == "" || seen[definition.Type()] {
			return nil, fmt.Errorf("analysis definitions require unique types and versions")
		}
		seen[definition.Type()] = true
	}
	return &Runner{database: database, definitions: definitions}, nil
}

// RunOnce is also the deterministic test seam. Failed users do not block others.
func (r *Runner) RunOnce(ctx context.Context) error {
	users, err := r.database.ListAnalysisUsers()
	if err != nil {
		return err
	}
	var firstError error
	for _, user := range users {
		if err := ctx.Err(); err != nil {
			return err
		}
		scoped, err := r.database.AnalysisUser(user)
		if err != nil {
			if firstError == nil {
				firstError = err
			}
			continue
		}
		observations := withPaymentObservations(ctx)
		for _, definition := range r.definitions {
			if err := r.run(observations, scoped, user, definition); err != nil && firstError == nil {
				firstError = err
			}
		}
	}
	return firstError
}

func (r *Runner) run(ctx context.Context, scoped store.AnalysisStore, user string, definition Definition) error {
	work, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if preparer, ok := definition.(interface {
		Prepare(context.Context, store.AnalysisStore, string) (Definition, error)
	}); ok {
		prepared, err := preparer.Prepare(work, scoped, user)
		if err != nil {
			return err
		}
		definition = prepared
	}
	run, input, claimed, err := scoped.ClaimAnalysis(definition.Type(), definition.Version())
	if err != nil || !claimed {
		return err
	}
	started := time.Now()
	logRunStarted(ctx, scoped, user, run)
	findings, analyzeErr := analyze(work, definition, input)
	problem := ""
	if errors.Is(analyzeErr, judgment.ErrUnavailable) && work.Err() == nil {
		problem = types.JudgmentUnavailable
	} else if errors.Is(analyzeErr, judgment.ErrPending) && work.Err() == nil {
		problem = types.JudgmentPending
	} else if analyzeErr != nil || work.Err() != nil {
		problem = "analysis-failed"
		findings = nil
	}
	// Incremental definitions publish per-stream from their stashed outcome.
	var completeErr error
	if committer, ok := definition.(interface {
		CompleteIncremental(types.AnalysisRun, string) error
	}); ok {
		completeErr = committer.CompleteIncremental(run, problem)
	} else {
		completeErr = scoped.CompleteAnalysis(run, findings, problem)
	}
	logRunFinished(ctx, scoped, user, run, findings, time.Since(started), completeErr)
	return completeErr
}

// analysisLogIDLimit bounds the transaction IDs one run log line carries.
// Logs name transactions by ID only; descriptions and amounts stay out.
const analysisLogIDLimit = 20

// logRunStarted records what a claimed run reads anew: the bank facts that
// changed after the type's latest succeeded run, through its input revision.
func logRunStarted(ctx context.Context, scoped store.AnalysisStore, user string, run types.AnalysisRun) {
	attrs := []any{"component", "analysis", "user_id", user, "analysis_type", run.Type, "run_id", run.ID, "input_revision", run.InputRevision}
	changes, err := scoped.ListAnalysisChanges(run.Type, run.InputRevision, analysisLogIDLimit)
	if err != nil {
		attrs = append(attrs, "changes_error", err.Error())
	} else {
		ids := make([]string, 0, len(changes.Facts))
		for _, fact := range changes.Facts {
			ids = append(ids, fact.TransactionID+":"+fact.Kind)
		}
		attrs = append(attrs, "after_revision", changes.AfterRevision, "change_count", changes.Total, "changed_transactions", ids)
	}
	slog.InfoContext(ctx, "analysis run started", attrs...)
}

// logRunFinished records the outcome the store saved, not the runner's
// intent: completion can supersede a run whose inputs moved, rewrite its
// problem, or skip a run a model clear removed. Flagged IDs are the run's
// detections; they are published only when the saved state is succeeded.
func logRunFinished(ctx context.Context, scoped store.AnalysisStore, user string, run types.AnalysisRun, findings []types.AnalysisDetection, elapsed time.Duration, completeErr error) {
	flagged := []string{}
	for _, finding := range findings {
		if finding.TransactionID != "" && len(flagged) < analysisLogIDLimit {
			flagged = append(flagged, finding.TransactionID+":"+finding.Kind)
		}
	}
	attrs := []any{"component", "analysis", "user_id", user, "analysis_type", run.Type, "run_id", run.ID, "input_revision", run.InputRevision,
		"duration_ms", elapsed.Milliseconds(), "finding_count", len(findings), "flagged_transactions", flagged}
	if completeErr != nil {
		slog.WarnContext(ctx, "analysis run not published", append(attrs, "error", completeErr.Error())...)
		return
	}
	state, problem := savedRunOutcome(scoped, run)
	attrs = append(attrs, "state", state)
	if problem != "" {
		attrs = append(attrs, "problem", problem)
	}
	if state != "succeeded" {
		slog.WarnContext(ctx, "analysis run not published", attrs...)
		return
	}
	slog.InfoContext(ctx, "analysis run finished", attrs...)
}

// savedRunOutcome reads the stored state of a completed run. A run that no
// longer leads its type was removed or replaced before it could publish.
func savedRunOutcome(scoped store.AnalysisStore, run types.AnalysisRun) (string, string) {
	runs, _, err := scoped.ListAnalysisRuns()
	if err != nil {
		return "unknown", "status-unavailable"
	}
	for _, saved := range runs {
		if saved.ID == run.ID {
			return saved.State, saved.Problem
		}
	}
	return "removed", "run-not-found"
}

func analyze(ctx context.Context, definition Definition, input types.AnalysisSnapshot) (findings []types.AnalysisDetection, err error) {
	defer func() {
		if recover() != nil {
			findings, err = nil, fmt.Errorf("analysis failed")
		}
	}()
	return definition.Analyze(ctx, input)
}

// Start owns its goroutine and waits for it on stop. Revision discovery makes
// input invalidation durable, including changes made while the server was down.
func (r *Runner) Start(parent context.Context, interval time.Duration, onError func(error)) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := r.RunOnce(ctx); err != nil && ctx.Err() == nil && onError != nil {
				onError(err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}
