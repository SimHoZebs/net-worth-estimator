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

// TransformSchema emits the same named, required array properties the
// struct fields produced before the map representation, plus
// additionalProperties:false, so the OpenAPI property set and required list
// are unchanged.
func evaluationTablesSchema(registry huma.Registry, itemType reflect.Type, itemHint string) *huma.Schema {
	properties := make(map[string]*huma.Schema, len(EvaluationTypeOrder))
	required := make([]string, len(EvaluationTypeOrder))
	for index, kind := range EvaluationTypeOrder {
		properties[kind] = &huma.Schema{
			Type:     huma.TypeArray,
			Nullable: true,
			Items:    registry.Schema(itemType, true, itemHint),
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
	return evaluationTablesSchema(registry, reflect.TypeFor[EvaluationInstance[JsonValue]](), "EvaluationInstanceInterface")
}

func (EvaluationResultTables) TransformSchema(registry huma.Registry, _ *huma.Schema) *huma.Schema {
	return evaluationTablesSchema(registry, reflect.TypeFor[EvaluationResultEnvelope](), "EvaluationResultEnvelope")
}
