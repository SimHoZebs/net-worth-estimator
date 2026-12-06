package domain

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Evaluation runtime. One ordered slice of concrete definitions carries
// every shipped check; the core loop never imports evaluator-specific logic.
//
// A definition declares its type, name, config handling, path evaluation,
// status verdict, and optional accumulation hooks. Simulator is the single
// flag that grants simulation permission; readers keep that flag false and
// answer from the cached path. The runtime holds every definition in input
// order and evaluates them with one context and one per-instance guard.

// EvaluationContext is passed to every evaluation hook.
type EvaluationContext struct {
	Path             *types.ProjectionPath
	MonteCarloSample *types.MonteCarloSample
	Timeline         *types.EvaluationTimeline
	DetailLevel      string // "detailed" | "summary"
}

// GetTimeline returns a source-agnostic timeline for deterministic readers.
// Callers may supply Timeline directly (projected or historical); otherwise
// it is derived from Path. Stochastic hooks keep using Path/MonteCarloSample.
func (c *EvaluationContext) GetTimeline() *types.EvaluationTimeline {
	if c == nil {
		return nil
	}
	if c.Timeline != nil {
		return c.Timeline
	}
	return types.TimelineFromPath(c.Path)
}

// PathResult is any evaluator-specific deterministic result value.
type PathResult interface {
	ToJSON() types.JsonValue
}

// Accumulator consumes per-sample path results.
type Accumulator interface{}

// binaryOutcomeAccumulator is shared by evaluations whose stochastic result
// is a success ratio plus percentiles of one measured amount.
type binaryOutcomeAccumulator struct {
	runCount     int
	successCount int
	amounts      []float64
}

func (a *binaryOutcomeAccumulator) add(success bool, amount float64) {
	a.runCount++
	if success {
		a.successCount++
	}
	a.amounts = append(a.amounts, amount)
}

func (a *binaryOutcomeAccumulator) successProbability() float64 {
	if a.runCount == 0 {
		return 0
	}
	return float64(a.successCount) / float64(a.runCount)
}

// binaryOutcomeStatus is the shared status verdict for evaluations whose
// stochastic payload carries one success probability under probabilityKey.
// When a probabilistic payload is present the verdict is satisfied only when
// that probability is exactly 1; otherwise it falls back to the
// deterministic result through satisfied.
func binaryOutcomeStatus(deterministic PathResult, probabilistic types.JsonValue, probabilityKey string, satisfied func(PathResult) bool) types.EvaluationResultStatus {
	if probabilistic != nil {
		payload, ok := probabilistic.(map[string]any)
		if !ok {
			return types.StatusNotSatisfied
		}
		probability, _ := payload[probabilityKey].(float64)
		if probability == 1 {
			return types.StatusSatisfied
		}
		return types.StatusNotSatisfied
	}
	if deterministic != nil && satisfied != nil && satisfied(deterministic) {
		return types.StatusSatisfied
	}
	return types.StatusNotSatisfied
}

// Evaluator is one concrete shipped evaluation definition.
type Evaluator struct {
	Type      string
	Name      string
	Simulator bool

	ParseConfig func(config any) (any, error)

	// HasReferences declares whether this kind's config can name account,
	// transaction, or schedule IDs at all. Account delete uses it to limit
	// the raw-ID fallback for malformed configs to kinds that can hold
	// references: in a kind like net worth threshold an ID appearing in
	// malformed config text is coincidence, not a dependency.
	HasReferences bool

	// References lists the account, transaction, and schedule IDs a raw
	// config names. It is the single authority account delete, supersede,
	// and missing-reference diagnostics read, so a kind cannot keep stale
	// references by falling through a per-kind switch elsewhere.
	References func(config any) (accountIDs, transactionIDs, scheduleIDs []string)

	// RewriteReferences rewrites the IDs a raw config names through one
	// mapping (account supersede). It returns the new config in the kind's
	// stored shape, whether anything changed, and an error when the config
	// cannot be rewritten.
	RewriteReferences func(config any, mapping ReferenceMapping) (any, bool, error)

	EvaluatePath func(ctx *EvaluationContext, config any) (PathResult, error)
	Status       func(deterministic PathResult, probabilistic types.JsonValue) types.EvaluationResultStatus

	DiagnoseConfig func(ctx *EvaluationContext, config any) []types.EvaluationDiagnostic

	CreateAccumulator func(config any, deterministicResult PathResult) (Accumulator, error)
	Accumulate        func(accumulator Accumulator, pathResult PathResult) error
	Finalize          func(accumulator Accumulator) (types.JsonValue, error)
}

// typedConfigParser adapts a typed parse-and-validate function to the runtime's
// generic config hook without duplicating the same forwarding closure per kind.
func typedConfigParser[T any](parse func(any) (T, error)) func(any) (any, error) {
	return func(config any) (any, error) {
		parsed, err := parse(config)
		if err != nil {
			return nil, err
		}
		return parsed, nil
	}
}

// ReferenceMapping rewrites the IDs evaluation configs name. Renames map an
// old ID to its replacement; removals drop the ID (and, for FI sources, the
// source naming a removed transaction).
type ReferenceMapping struct {
	Accounts            map[string]string
	Transactions        map[string]string
	Schedules           map[string]string
	RemovedAccounts     map[string]bool
	RemovedTransactions map[string]bool
	RemovedSchedules    map[string]bool
}

// RegisteredEvaluationDefinition returns the registered definition for an
// evaluation kind. It is the store's kind authority: one registry answers
// validity everywhere instead of a separate hand-kept set.
func RegisteredEvaluationDefinition(kind string) (*Evaluator, bool) {
	return evaluationRegistryInstance.Get(kind)
}

// ValidateEvaluationConfig parses one authored evaluation config by kind,
// sharing the write path's single parser and diagnostics. Unknown kinds are
// rejected, like every other boundary rejects them.
func ValidateEvaluationConfig(kind string, config any) error {
	definition, ok := evaluationRegistryInstance.Get(kind)
	if !ok {
		return fmt.Errorf("unknown evaluation type %q", kind)
	}
	return definition.ValidateConfig(config)
}

// ValidateConfig validates a raw config through the evaluator's single parse
// hook. Model validation and runtime parsing therefore share one authority and
// one set of diagnostics; the parsed value is discarded here.
func (e *Evaluator) ValidateConfig(config any) error {
	if e == nil || e.ParseConfig == nil {
		return nil
	}
	_, err := e.ParseConfig(config)
	return err
}

// IsSimulator reports whether this definition may run simulations.
func (e *Evaluator) IsSimulator() bool { return e != nil && e.Simulator }

// EvaluationRegistry is the process-wide ordered definition set.
type EvaluationRegistry struct {
	definitions []*Evaluator
}

func NewEvaluationRegistry() *EvaluationRegistry { return &EvaluationRegistry{} }

// Register appends one definition. Duplicate types panic, as does a
// definition without the reference hooks: without them account delete and
// supersede would silently keep stale references.
func (r *EvaluationRegistry) Register(definition *Evaluator) {
	if definition == nil {
		panic("Evaluation definition must not be nil.")
	}
	if definition.References == nil || definition.RewriteReferences == nil {
		panic(fmt.Sprintf("Evaluation definition %q must declare References and RewriteReferences.", definition.Type))
	}
	if _, exists := r.Get(definition.Type); exists {
		panic(fmt.Sprintf("Evaluation definition %q is already registered.", definition.Type))
	}
	r.definitions = append(r.definitions, definition)
}

// Get returns the definition for a type, if registered.
func (r *EvaluationRegistry) Get(evaluationType string) (*Evaluator, bool) {
	for _, definition := range r.definitions {
		if definition.Type == evaluationType {
			return definition, true
		}
	}
	return nil, false
}

// readerSimGuard counts active reader EvaluatePath calls. While
// nonzero, the simulation entry points below refuse to run: a reader
// must answer from the cached path, never rerun the base simulation.
// readerSimEval names the guarded evaluation for diagnostics.
var readerSimGuard int32
var readerSimEvalMu sync.Mutex
var readerSimEval string

// simulatorSimDepth counts in-flight simulator EvaluatePath calls.
// Simulators run simulations by design, so their resimulation never counts
// as a reader violation even when a concurrent request holds the reader
// guard above: the guard is process-global while requests evaluate
// concurrently (base and eval-overlay requests from one page overlap).
var simulatorSimDepth int32

// orchestratorSimDepth counts in-flight orchestrator simulations: the base
// path builder and the stochastic sample projector. Simulation is concurrent
// by design (sample workers run while the coordinator evaluates), so the
// resimulation refusal below exempts orchestrator-initiated runs and
// simulator evaluations, and only fires for simulation entered from inside
// a guarded reader evaluation with no orchestrator simulation or simulator
// evaluation in flight.
var orchestratorSimDepth int32

func readerSimulationBlocked() (string, bool) {
	if atomic.LoadInt32(&readerSimGuard) == 0 {
		return "", false
	}
	if atomic.LoadInt32(&orchestratorSimDepth) > 0 {
		return "", false
	}
	if atomic.LoadInt32(&simulatorSimDepth) > 0 {
		return "", false
	}
	readerSimEvalMu.Lock()
	defer readerSimEvalMu.Unlock()
	return readerSimEval, true
}

// withOrchestratorSim marks fn as an orchestrator-initiated simulation run.
func withOrchestratorSim(fn func()) {
	atomic.AddInt32(&orchestratorSimDepth, 1)
	defer atomic.AddInt32(&orchestratorSimDepth, -1)
	fn()
}

// orchestratedPrepare runs PrepareSimulationRequest as an orchestrator: the
// base path builder and the stochastic sampler simulate concurrently with
// evaluation by design, so their runs never count as reader violations.
func orchestratedPrepare(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, overrides types.ModelOverrides, monteCarloSample *types.MonteCarloSample) (prepared *types.PreparedProjection, err error) {
	withOrchestratorSim(func() {
		prepared, err = PrepareSimulationRequest(model, settings, overrides, monteCarloSample)
	})
	return prepared, err
}

// orchestratedSimulate runs Simulate as an orchestrator (see above).
func orchestratedSimulate(request types.SimulationRequest) (run types.SimulationRun, err error) {
	withOrchestratorSim(func() {
		run, err = Simulate(request)
	})
	return run, err
}

// requireResimulationAllowed reports a violation when a reader
// evaluation attempts to rerun the base simulation.
//
// The guard counters are process-wide, so concurrent requests interleave:
// a simulator branch in one request may start while another request holds
// a short reader window. Reader windows are brief by contract (readers
// answer from the cached path), so a blocked simulation waits briefly and
// retries instead of failing at once. A genuine violation nests in the
// same call stack, so the guard never clears and the call still fails
// after the bound, preserving the diagnostic.
//
// resimGuardTries and resimGuardPause bound that wait. Tests shrink them;
// production keeps the default 50x20ms (~1s ceiling).
var resimGuardTries = 50
var resimGuardPause = 20 * time.Millisecond

func requireResimulationAllowed(caller string) error {
	tries := resimGuardTries
	if tries < 1 {
		tries = 1
	}
	firstEval := ""
	for attempt := 0; attempt < tries; attempt++ {
		if evalType, blocked := readerSimulationBlocked(); blocked {
			if firstEval == "" {
				firstEval = evalType
			}
			if attempt+1 == tries {
				return fmt.Errorf("reader evaluation %q must not rerun the base simulation via %s; register as SimulatorDefinition to run simulations", firstEval, caller)
			}
			time.Sleep(resimGuardPause)
			continue
		}
		return nil
	}
	return nil
}

// withReaderGuard runs fn with resimulation refused when the definition
// is a reader. Simulator evaluations run unguarded and mark their own
// depth so concurrent readers in other requests never block them.
func withReaderGuard(definition *Evaluator, evalType string, fn func() (PathResult, error)) (PathResult, error) {
	if definition != nil && definition.Simulator {
		atomic.AddInt32(&simulatorSimDepth, 1)
		defer atomic.AddInt32(&simulatorSimDepth, -1)
		return fn()
	}
	readerSimEvalMu.Lock()
	readerSimEval = evalType
	readerSimEvalMu.Unlock()
	atomic.AddInt32(&readerSimGuard, 1)
	defer atomic.AddInt32(&readerSimGuard, -1)
	return fn()
}

type instanceRuntime struct {
	evaluationType string
	configuredRaw  any // parsed config from the definition's ParseConfig hook
	instanceID     string
	name           string
	definition     *Evaluator
	diagnostics    []types.EvaluationDiagnostic

	deterministic    PathResult
	probabilistic    types.JsonValue
	accumulator      Accumulator
	stochasticFailed bool
	// projectionUnavailable records that deterministic evaluation was
	// skipped because no timeline exists.
	projectionUnavailable bool
}

func (r *instanceRuntime) hasErrors() bool {
	for _, diagnostic := range r.diagnostics {
		if diagnostic.Severity == "error" {
			return true
		}
	}
	return false
}

func errorDiagnostic(code string, err error) types.EvaluationDiagnostic {
	return types.EvaluationDiagnostic{Code: code, Severity: "error", Message: err.Error()}
}

func (r *instanceRuntime) evaluateDeterministic(ctx *EvaluationContext) {
	if r.definition == nil || r.hasErrors() {
		return
	}
	if ctx.GetTimeline() == nil {
		r.projectionUnavailable = true
		r.diagnostics = append(r.diagnostics, types.EvaluationDiagnostic{
			Code:     "projection-unavailable",
			Severity: "info",
			Message:  "Projection data is unavailable for this evaluation.",
		})
		return
	}
	r.projectionUnavailable = false
	if r.definition.DiagnoseConfig != nil {
		r.diagnostics = append(r.diagnostics, r.definition.DiagnoseConfig(ctx, r.configuredRaw)...)
	}
	result, err := withReaderGuard(r.definition, r.evaluationType, func() (PathResult, error) {
		return r.definition.EvaluatePath(ctx, r.configuredRaw)
	})
	if err != nil {
		r.diagnostics = append(r.diagnostics, errorDiagnostic("evaluation-runtime-error", err))
		return
	}
	r.deterministic = result
}

func (r *instanceRuntime) startStochastic(configuredConfig any) {
	if r.definition == nil || r.deterministic == nil || r.hasErrors() {
		return
	}
	accumulator, err := r.definition.CreateAccumulator(configuredConfig, r.deterministic)
	if err != nil {
		r.stochasticFailed = true
		r.diagnostics = append(r.diagnostics, errorDiagnostic("evaluation-accumulator-error", err))
		return
	}
	r.accumulator = accumulator
}

func (r *instanceRuntime) consume(ctx *EvaluationContext) {
	if r.definition == nil || r.accumulator == nil || r.stochasticFailed || ctx.GetTimeline() == nil {
		return
	}
	pathResult, err := withReaderGuard(r.definition, r.evaluationType, func() (PathResult, error) {
		return r.definition.EvaluatePath(ctx, r.configuredRaw)
	})
	if err == nil {
		err = r.definition.Accumulate(r.accumulator, pathResult)
	}
	if err != nil {
		r.stochasticFailed = true
		r.probabilistic = nil
		r.diagnostics = append(r.diagnostics, errorDiagnostic("evaluation-runtime-error", err))
	}
}

func (r *instanceRuntime) finalize() {
	if r.definition == nil || r.accumulator == nil || r.stochasticFailed {
		return
	}
	result, err := r.definition.Finalize(r.accumulator)
	if err != nil {
		r.stochasticFailed = true
		r.probabilistic = nil
		r.diagnostics = append(r.diagnostics, errorDiagnostic("evaluation-finalize-error", err))
		return
	}
	r.probabilistic = result
}

// envelope stays indeterminate for an evaluation skipped for a missing
// timeline instead of asking the definition to judge absent results.
// Error diagnostics still give warning, and evaluations that ran go
// through the definition's Status.
func (r *instanceRuntime) envelope() types.EvaluationResultEnvelope {
	status := types.StatusIndeterminate
	if r.hasErrors() {
		status = types.StatusWarning
	} else if r.definition != nil && !r.projectionUnavailable {
		status = r.definition.Status(r.deterministic, r.probabilistic)
	}
	envelope := types.EvaluationResultEnvelope{
		InstanceID:    r.instanceID,
		Name:          r.name,
		Status:        status,
		Deterministic: nil,
		Probabilistic: r.probabilistic,
		Diagnostics:   ensureDiagnosticSlice(r.diagnostics),
	}
	if r.deterministic != nil {
		envelope.Deterministic = r.deterministic.ToJSON()
	}
	return envelope
}

// EvaluationRuntimeSet builds runtimes over configured evaluation tables.
type EvaluationRuntimeSet struct {
	runtimes []*instanceRuntime
}

type rawInstance struct {
	evaluationType string
	instanceID     string
	name           string
	enabled        bool
	rawConfig      any
}

func rawInstances(tables *types.EvaluationTables) []rawInstance {
	var instances []rawInstance
	appendTable := func(evaluationType string, items []types.EvaluationInstance[types.JsonValue]) {
		for _, item := range items {
			instances = append(instances, rawInstance{
				evaluationType: evaluationType,
				instanceID:     item.InstanceID,
				name:           item.Name,
				enabled:        item.Enabled,
				rawConfig:      item.Config,
			})
		}
	}
	for _, kind := range types.EvaluationTypeOrder {
		appendTable(kind, tables.Rows[kind])
	}
	return instances
}

// NewEvaluationRuntimeSet creates a runtime set from evaluation tables.
func NewEvaluationRuntimeSet(tables *types.EvaluationTables, registry *EvaluationRegistry) *EvaluationRuntimeSet {
	instances := rawInstances(tables)
	idCounts := map[string]int{}
	for _, instance := range instances {
		idCounts[instance.instanceID]++
	}
	set := &EvaluationRuntimeSet{}
	seenIDs := map[string]bool{}
	for _, instance := range instances {
		if seenIDs[instance.instanceID] {
			continue
		}
		seenIDs[instance.instanceID] = true
		runtimeInstance := &instanceRuntime{
			evaluationType: instance.evaluationType,
			configuredRaw:  instance.rawConfig,
			instanceID:     instance.instanceID,
			name:           instance.name,
		}
		if strings.TrimSpace(instance.instanceID) == "" || idCounts[instance.instanceID] > 1 {
			message := fmt.Sprintf("Evaluation instance ID %q is duplicated.", instance.instanceID)
			if strings.TrimSpace(instance.instanceID) == "" {
				message = "Evaluation instance ID is required."
			}
			runtimeInstance.diagnostics = append(runtimeInstance.diagnostics, types.EvaluationDiagnostic{
				Code:     "duplicate-evaluation-instance-id",
				Severity: "error",
				Message:  message,
			})
			set.runtimes = append(set.runtimes, runtimeInstance)
			continue
		}
		if !instance.enabled {
			runtimeInstance.diagnostics = append(runtimeInstance.diagnostics, types.EvaluationDiagnostic{
				Code:     "evaluation-disabled",
				Severity: "info",
				Message:  "Evaluation is disabled.",
			})
			set.runtimes = append(set.runtimes, runtimeInstance)
			continue
		}
		definition, ok := registry.Get(instance.evaluationType)
		if !ok {
			runtimeInstance.diagnostics = append(runtimeInstance.diagnostics, types.EvaluationDiagnostic{
				Code:     "unknown-evaluation-definition",
				Severity: "error",
				Message:  fmt.Sprintf("No evaluator is registered for %q.", instance.evaluationType),
			})
			set.runtimes = append(set.runtimes, runtimeInstance)
			continue
		}
		parsedConfig, err := definition.ParseConfig(instance.rawConfig)
		if err != nil {
			runtimeInstance.diagnostics = append(runtimeInstance.diagnostics, errorDiagnostic("invalid-evaluation-config", err))
			set.runtimes = append(set.runtimes, runtimeInstance)
			continue
		}
		runtimeInstance.definition = definition
		runtimeInstance.configuredRaw = parsedConfig
		set.runtimes = append(set.runtimes, runtimeInstance)
	}
	return set
}

// EvaluateDeterministic runs all enabled evaluators once over the path.
func (s *EvaluationRuntimeSet) EvaluateDeterministic(ctx *EvaluationContext) {
	for _, runtimeInstance := range s.runtimes {
		runtimeInstance.evaluateDeterministic(ctx)
	}
}

// StartStochastic creates accumulators for enabled evaluators.
func (s *EvaluationRuntimeSet) StartStochastic() {
	for _, runtimeInstance := range s.runtimes {
		runtimeInstance.startStochastic(runtimeInstance.configuredRaw)
	}
}

// Consume feeds a sampled path into accumulators.
func (s *EvaluationRuntimeSet) Consume(ctx *EvaluationContext) {
	for _, runtimeInstance := range s.runtimes {
		runtimeInstance.consume(ctx)
	}
}

// Finalize completes stochastic aggregation.
func (s *EvaluationRuntimeSet) Finalize() {
	for _, runtimeInstance := range s.runtimes {
		runtimeInstance.finalize()
	}
}

// Result collects envelopes into ordered result tables.
func (s *EvaluationRuntimeSet) Result() types.EvaluationResultCollection {
	collection := types.EvaluationResultCollection{
		Evaluations: types.EmptyEvaluationResultTables(),
	}
	for _, kind := range types.EvaluationTypeOrder {
		for _, runtimeInstance := range s.runtimes {
			if runtimeInstance.evaluationType == kind {
				collection.Evaluations.Rows[kind] = append(collection.Evaluations.Rows[kind], runtimeInstance.envelope())
			}
		}
	}
	return collection
}

func ensureDiagnosticSlice(diagnostics []types.EvaluationDiagnostic) []types.EvaluationDiagnostic {
	if diagnostics == nil {
		return []types.EvaluationDiagnostic{}
	}
	return diagnostics
}
