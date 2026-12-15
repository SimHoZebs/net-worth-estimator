package types

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
)

// Kind-keyed table codecs. EvaluationTypeOrder is the only kind list: the
// wire object writes every kind in that order with [] for empty tables, and
// decoding rejects unknown keys. A missing or null table decodes as empty
// because stored model JSON predates newer kinds and the frontend sends
// null for tables it has not filled; both were accepted before the map
// representation and stay accepted here.

func evaluationKindKnown(kind string) bool {
	for _, known := range EvaluationTypeOrder {
		if known == kind {
			return true
		}
	}
	return false
}

func marshalKindTables[T any](rows map[string][]T) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for index, kind := range EvaluationTypeOrder {
		if index > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(kind)
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		table := rows[kind]
		if table == nil {
			table = []T{}
		}
		encoded, err := json.Marshal(table)
		if err != nil {
			return nil, err
		}
		buf.Write(encoded)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func unmarshalKindTables[T any](data []byte) (map[string][]T, error) {
	rows := make(map[string][]T, len(EvaluationTypeOrder))
	for _, kind := range EvaluationTypeOrder {
		rows[kind] = []T{}
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return rows, nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	for key, value := range raw {
		if !evaluationKindKnown(key) {
			return nil, fmt.Errorf("unknown evaluation table %q", key)
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			continue
		}
		var table []T
		if err := json.Unmarshal(value, &table); err != nil {
			return nil, fmt.Errorf("evaluation table %q: %w", key, err)
		}
		if table == nil {
			table = []T{}
		}
		rows[key] = table
	}
	return rows, nil
}

func (t EvaluationTables) MarshalJSON() ([]byte, error) {
	return marshalKindTables(t.Rows)
}

func (t *EvaluationTables) UnmarshalJSON(data []byte) error {
	rows, err := unmarshalKindTables[EvaluationInstance[JsonValue]](data)
	if err != nil {
		return err
	}
	t.Rows = rows
	return nil
}

func (t EvaluationResultTables) MarshalJSON() ([]byte, error) {
	return marshalKindTables(t.Rows)
}

func (t *EvaluationResultTables) UnmarshalJSON(data []byte) error {
	rows, err := unmarshalKindTables[EvaluationResultEnvelope](data)
	if err != nil {
		return err
	}
	t.Rows = rows
	return nil
}

// evaluationWireTypes are the per-kind config and result wire types an
// evaluator registration declares. The domain registry populates the map
// at init (see RegisterEvaluationKindWireTypes); kinds without an entry
// fall back to the generic instance/envelope schemas.
type evaluationWireTypes struct {
	config        reflect.Type
	deterministic reflect.Type
	probabilistic reflect.Type
}

var evaluationKindWireTypes = map[string]evaluationWireTypes{}

// RegisterEvaluationKindWireTypes records one kind's declared wire types
// for the OpenAPI table schemas. Incomplete declarations are ignored so
// test-local definitions never shadow a shipped kind.
func RegisterEvaluationKindWireTypes(kind string, config, deterministic, probabilistic reflect.Type) {
	// A nil probabilistic type is a complete declaration for kinds that
	// never accumulate stochastically: their envelopes always carry a
	// null probabilistic payload (see evaluationResultKindSchema).
	if config == nil || deterministic == nil {
		return
	}
	evaluationKindWireTypes[kind] = evaluationWireTypes{
		config: config, deterministic: deterministic, probabilistic: probabilistic,
	}
}

func nullableRefSchema(registry huma.Registry, itemType reflect.Type) *huma.Schema {
	return &huma.Schema{
		AnyOf: []*huma.Schema{
			registry.Schema(itemType, true, ""),
			{Type: huma.TypeNull},
		},
	}
}

// configKindSchema describes a kind's config properties without turning
// the schema into a second validator: the kind parsers stay the runtime
// authority, and they accept shapes a strict struct schema would reject
// (absent fields they default, null lists they normalize, fractional
// numbers they truncate), so the clone is relaxed recursively — no
// required lists, no additionalProperties ban, integer becomes number,
// and enum/range/length constraints the parsers own are dropped.
// Property types still give generated clients the per-kind config shape.
func configKindSchema(registry huma.Registry, configType reflect.Type) *huma.Schema {
	ref := registry.Schema(configType, true, "")
	component := registry.SchemaFromRef(ref.Ref)
	if component == nil {
		return relaxConfigSchema(registry, ref, map[string]bool{})
	}
	return relaxConfigSchema(registry, component, map[string]bool{})
}

// relaxConfigSchema deep-copies a config schema, resolving $refs to the
// registered components, and strips every constraint a kind parser may
// legitimately accept past. Anything a parser accepts must pass the
// schema; the parsers then apply their own stricter rules with their own
// diagnostics.
func relaxConfigSchema(registry huma.Registry, schema *huma.Schema, activeRefs map[string]bool) *huma.Schema {
	if schema == nil {
		return nil
	}
	if schema.Ref != "" {
		if activeRefs[schema.Ref] {
			clone := *schema
			return &clone
		}
		component := registry.SchemaFromRef(schema.Ref)
		if component == nil {
			clone := *schema
			return &clone
		}
		activeRefs[schema.Ref] = true
		relaxed := relaxConfigSchema(registry, component, activeRefs)
		delete(activeRefs, schema.Ref)
		return relaxed
	}
	clone := *schema
	clone.Required = nil
	clone.AdditionalProperties = nil
	clone.Enum = nil
	clone.Const = nil
	clone.Minimum = nil
	clone.ExclusiveMinimum = nil
	clone.Maximum = nil
	clone.ExclusiveMaximum = nil
	clone.MultipleOf = nil
	clone.Pattern = ""
	clone.MinLength = nil
	clone.MaxLength = nil
	clone.MinItems = nil
	clone.MaxItems = nil
	clone.UniqueItems = false
	clone.MinProperties = nil
	clone.MaxProperties = nil
	clone.DependentRequired = nil
	if clone.Type == huma.TypeInteger {
		clone.Type = huma.TypeNumber
		clone.Format = ""
	}
	if clone.Items != nil {
		clone.Items = relaxConfigSchema(registry, clone.Items, activeRefs)
	}
	if clone.Properties != nil {
		properties := make(map[string]*huma.Schema, len(clone.Properties))
		for key, property := range clone.Properties {
			properties[key] = relaxConfigSchema(registry, property, activeRefs)
		}
		clone.Properties = properties
	}
	clone.AnyOf = relaxConfigSchemas(registry, clone.AnyOf, activeRefs)
	clone.OneOf = relaxConfigSchemas(registry, clone.OneOf, activeRefs)
	clone.AllOf = relaxConfigSchemas(registry, clone.AllOf, activeRefs)
	if clone.Not != nil {
		clone.Not = relaxConfigSchema(registry, clone.Not, activeRefs)
	}
	return &clone
}

func relaxConfigSchemas(registry huma.Registry, schemas []*huma.Schema, activeRefs map[string]bool) []*huma.Schema {
	if schemas == nil {
		return nil
	}
	relaxed := make([]*huma.Schema, len(schemas))
	for index, schema := range schemas {
		relaxed[index] = relaxConfigSchema(registry, schema, activeRefs)
	}
	return relaxed
}

func evaluationInstanceKindSchema(registry huma.Registry, wire evaluationWireTypes) *huma.Schema {
	return &huma.Schema{
		Type:                 huma.TypeObject,
		Required:             []string{"instanceId", "name", "enabled", "config"},
		AdditionalProperties: false,
		Properties: map[string]*huma.Schema{
			"instanceId": {Type: huma.TypeString},
			"name":       {Type: huma.TypeString},
			"enabled":    {Type: huma.TypeBoolean},
			"config":     configKindSchema(registry, wire.config),
		},
	}
}

// probabilisticKindSchema describes one kind's probabilistic payload.
// Kinds without a probabilistic type never produce one, so the field is
// exactly null; the envelope field itself stays present and nullable.
func probabilisticKindSchema(registry huma.Registry, probabilistic reflect.Type) *huma.Schema {
	if probabilistic == nil {
		return &huma.Schema{Type: huma.TypeNull}
	}
	return nullableRefSchema(registry, probabilistic)
}

func evaluationResultKindSchema(registry huma.Registry, wire evaluationWireTypes) *huma.Schema {
	return &huma.Schema{
		Type:                 huma.TypeObject,
		Required:             []string{"instanceId", "status", "deterministic", "probabilistic", "diagnostics"},
		AdditionalProperties: false,
		Properties: map[string]*huma.Schema{
			"instanceId": {Type: huma.TypeString},
			"status": {
				Type: huma.TypeString,
				Enum: []any{
					string(StatusSatisfied), string(StatusNotSatisfied),
					string(StatusWarning), string(StatusIndeterminate),
				},
			},
			"deterministic": nullableRefSchema(registry, wire.deterministic),
			"probabilistic": probabilisticKindSchema(registry, wire.probabilistic),
			"diagnostics": {
				Type:     huma.TypeArray,
				Nullable: true,
				Items:    registry.Schema(reflect.TypeFor[EvaluationDiagnostic](), true, ""),
			},
		},
	}
}

// TransformSchema emits the named, required array properties the struct
// fields produced before the map representation, plus
// additionalProperties:false. Each property's items carry that kind's
// declared config or result schemas, because the tables are keyed by
// kind and the generic instance/envelope types carry no kind
// discriminator of their own. Runtime config validation stays in the
// kind parsers; these schemas only describe the wire shapes.
func evaluationTablesSchema(registry huma.Registry, itemFor func(huma.Registry, string) *huma.Schema) *huma.Schema {
	properties := make(map[string]*huma.Schema, len(EvaluationTypeOrder))
	required := make([]string, len(EvaluationTypeOrder))
	for index, kind := range EvaluationTypeOrder {
		properties[kind] = &huma.Schema{
			Type:     huma.TypeArray,
			Nullable: true,
			Items:    itemFor(registry, kind),
		}
		required[index] = kind
	}
	return &huma.Schema{
		Type:                 huma.TypeObject,
		Required:             required,
		AdditionalProperties: false,
		Properties:           properties,
	}
}

func (EvaluationTables) TransformSchema(registry huma.Registry, _ *huma.Schema) *huma.Schema {
	return evaluationTablesSchema(registry, func(registry huma.Registry, kind string) *huma.Schema {
		if wire, ok := evaluationKindWireTypes[kind]; ok {
			return evaluationInstanceKindSchema(registry, wire)
		}
		return registry.Schema(reflect.TypeFor[EvaluationInstance[JsonValue]](), true, "EvaluationInstanceInterface")
	})
}

func (EvaluationResultTables) TransformSchema(registry huma.Registry, _ *huma.Schema) *huma.Schema {
	return evaluationTablesSchema(registry, func(registry huma.Registry, kind string) *huma.Schema {
		if wire, ok := evaluationKindWireTypes[kind]; ok {
			return evaluationResultKindSchema(registry, wire)
		}
		return registry.Schema(reflect.TypeFor[EvaluationResultEnvelope](), true, "EvaluationResultEnvelope")
	})
}
