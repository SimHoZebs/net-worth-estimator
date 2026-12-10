package domain

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Evaluation runtime. One ordered slice of concrete definitions carries
// every shipped check; the core loop never imports evaluator-specific logic.
//
// A definition declares its type, name, config handling, path evaluation,
// status verdict, and optional accumulation hooks, plus whether it needs
// the projection path (NeedsPath). The runtime holds every definition in
// input order and hands each hook a context view matched to that
// declaration: readers receive a ReaderContext holding only the timeline,
// the detail level, and (as a hook argument) their parsed config, while a
// NeedsPath definition receives a PathContext holding the projection path
// and the Monte Carlo sample. The timeline still embeds the effective
// model and the projection start state, so readers can see those; what
// they cannot see is the ProjectionPath itself or the Monte Carlo sample.
// No runtime guard enforces this: the split is structural, and a test
// over the reader definition sources forbids simulation entry points.

// EvaluationInputs is the orchestrator-supplied input to one runtime pass:
// the deterministic or sampled projection path, its Monte Carlo sample (if
// any), an optional caller-supplied timeline, and the detail level. Hooks
// never receive this type; the runtime derives the per-definition
// ReaderContext or PathContext view from it. Timeline, when set, wins over
// the timeline derived from Path for reader views, exactly as a
// caller-supplied historical timeline would.
type EvaluationInputs struct {
	Path             *types.ProjectionPath
	MonteCarloSample *types.MonteCarloSample
	Timeline         *types.EvaluationTimeline
	DetailLevel      string // "detailed" | "summary"
}

// timeline returns the timeline for this pass: the
// caller-supplied Timeline when set, otherwise the timeline derived from
// Path. It is nil when neither is available.
func (in *EvaluationInputs) timeline() *types.EvaluationTimeline {
	if in == nil {
		return nil
	}
	if in.Timeline != nil {
		return in.Timeline
	}
	return types.TimelineFromPath(in.Path)
}

// readerContext builds the timeline-only view handed to reader hooks.
func (in *EvaluationInputs) readerContext() *ReaderContext {
	if in == nil {
		return &ReaderContext{}
	}
	return &ReaderContext{Timeline: in.timeline(), DetailLevel: in.DetailLevel}
}

// pathContext builds the path-and-sample view handed to a NeedsPath hook.
func (in *EvaluationInputs) pathContext() *PathContext {
	if in == nil {
		return &PathContext{}
	}
	return &PathContext{Path: in.Path, MonteCarloSample: in.MonteCarloSample, DetailLevel: in.DetailLevel}
}

// ReaderContext is the context passed to reader evaluation hooks. It holds
// only the timeline and the detail level: no projection path and no Monte
// Carlo sample. The timeline still embeds the effective model and the
// projection start state (EffectiveModel and
// ProjectionStartTransactionState, with its start and end dates).
type ReaderContext struct {
	Timeline    *types.EvaluationTimeline
	DetailLevel string // "detailed" | "summary"
}

// GetTimeline returns the timeline for this pass.
func (c *ReaderContext) GetTimeline() *types.EvaluationTimeline {
	if c == nil {
		return nil
	}
	return c.Timeline
}

// PathContext is the context passed to the evaluation hook of a definition
// that declares NeedsPath. It holds the projection path (deterministic or
// sampled) and its Monte Carlo sample, so a stochastic pass hands the
// sampled path and sample to the NeedsPath definition.
type PathContext struct {
	Path             *types.ProjectionPath
	MonteCarloSample *types.MonteCarloSample
	DetailLevel      string // "detailed" | "summary"
}

// GetTimeline returns the timeline derived from Path.
func (c *PathContext) GetTimeline() *types.EvaluationTimeline {
	if c == nil {
		return nil
	}
	return types.TimelineFromPath(c.Path)
}

// PathResult is any evaluator-specific deterministic result value. Each
// kind returns its typed wire struct; the envelope marshals it directly
// from its JSON tags.
type PathResult interface{}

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
// stochastic payload carries one success probability, read by probability
// from the kind's typed probabilistic struct. When a probabilistic payload
// is present the verdict is satisfied only when that probability is
// exactly 1; otherwise it falls back to the deterministic result through
// satisfied.
func binaryOutcomeStatus(deterministic PathResult, probabilistic types.JsonValue, probabilityOf func(types.JsonValue) (float64, bool), satisfied func(PathResult) bool) types.EvaluationResultStatus {
	if probabilistic != nil {
		probability, ok := probabilityOf(probabilistic)
		if !ok {
			return types.StatusNotSatisfied
		}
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
	Type string
	Name string

	// NeedsPath declares that this definition receives the projection
	// path and Monte Carlo sample (PathContext), via EvaluateWithPath,
	// instead of only the timeline (ReaderContext), via EvaluatePath.
	// Only financial independence declares it; readers leave it false.
	NeedsPath bool

	ParseConfig func(config any) (any, error)

	// ConfigType, DeterministicType and ProbabilisticType declare the
	// kind's typed wire shapes. The types package's table codec reads
	// them (via the init-time registration in project.go) to emit
	// per-kind OpenAPI schemas; ParseConfig above stays the single
	// runtime validator, so the schemas describe without re-validating
	// beyond Huma's structural checks.
	ConfigType        reflect.Type
	DeterministicType reflect.Type
	ProbabilisticType reflect.Type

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

	// EvaluatePath runs a reader definition over the timeline view.
	EvaluatePath func(ctx *ReaderContext, config any) (PathResult, error)
	// EvaluateWithPath runs a NeedsPath definition over the path view.
	// Exactly one of EvaluatePath and EvaluateWithPath runs per pass,
	// chosen by NeedsPath.
	EvaluateWithPath func(ctx *PathContext, config any) (PathResult, error)
	Status           func(deterministic PathResult, probabilistic types.JsonValue) types.EvaluationResultStatus

	DiagnoseConfig func(ctx *ReaderContext, config any) []types.EvaluationDiagnostic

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

// EvaluationRegistry is the process-wide ordered definition set.
type EvaluationRegistry struct {
	definitions []*Evaluator
}

func NewEvaluationRegistry() *EvaluationRegistry { return &EvaluationRegistry{} }

// Register appends one definition. Duplicate types panic, as does a
// definition without the reference hooks (without them account delete and
// supersede would silently keep stale references) or with a NeedsPath
// declaration that disagrees with its EvaluateWithPath hook.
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
	if definition.NeedsPath && definition.EvaluateWithPath == nil {
		panic(fmt.Sprintf("Evaluation definition %q declares NeedsPath but has no EvaluateWithPath hook.", definition.Type))
	}
	if definition.NeedsPath && definition.EvaluatePath != nil {
		panic(fmt.Sprintf("Evaluation definition %q declares NeedsPath but also an EvaluatePath hook that would never run.", definition.Type))
	}
	if !definition.NeedsPath && definition.EvaluateWithPath != nil {
		panic(fmt.Sprintf("Evaluation definition %q declares EvaluateWithPath without NeedsPath.", definition.Type))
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

type instanceRuntime struct {
	evaluationType string
	configuredRaw  any // parsed config from the definition's ParseConfig hook
	instanceID     string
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

// evaluate runs the definition's path hook with the context view its
// NeedsPath declaration selects: the path and sample for a NeedsPath
// definition, otherwise only the timeline and detail level.
func (r *instanceRuntime) evaluate(inputs *EvaluationInputs) (PathResult, error) {
	if r.definition.NeedsPath {
		return r.definition.EvaluateWithPath(inputs.pathContext(), r.configuredRaw)
	}
	return r.definition.EvaluatePath(inputs.readerContext(), r.configuredRaw)
}

func (r *instanceRuntime) evaluateDeterministic(inputs *EvaluationInputs) {
	if r.definition == nil || r.hasErrors() {
		return
	}
	if inputs.timeline() == nil {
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
		r.diagnostics = append(r.diagnostics, r.definition.DiagnoseConfig(inputs.readerContext(), r.configuredRaw)...)
	}
	result, err := r.evaluate(inputs)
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

func (r *instanceRuntime) consume(inputs *EvaluationInputs) {
	if r.definition == nil || r.accumulator == nil || r.stochasticFailed || inputs.timeline() == nil {
		return
	}
	pathResult, err := r.evaluate(inputs)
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
		Status:        status,
		Deterministic: nil,
		Probabilistic: r.probabilistic,
		Diagnostics:   ensureDiagnosticSlice(r.diagnostics),
	}
	if r.deterministic != nil {
		envelope.Deterministic = r.deterministic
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
func (s *EvaluationRuntimeSet) EvaluateDeterministic(inputs *EvaluationInputs) {
	for _, runtimeInstance := range s.runtimes {
		runtimeInstance.evaluateDeterministic(inputs)
	}
}

// StartStochasticForKind creates accumulators for enabled evaluators of one
// kind. Stochastic accumulation is scoped to the kind the range consumer
// reads; other kinds keep their deterministic envelopes and never accumulate.
func (s *EvaluationRuntimeSet) StartStochasticForKind(kind string) {
	for _, runtimeInstance := range s.runtimes {
		if runtimeInstance.evaluationType != kind {
			continue
		}
		runtimeInstance.startStochastic(runtimeInstance.configuredRaw)
	}
}

// Consume feeds a sampled path into accumulators.
func (s *EvaluationRuntimeSet) Consume(inputs *EvaluationInputs) {
	for _, runtimeInstance := range s.runtimes {
		runtimeInstance.consume(inputs)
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
