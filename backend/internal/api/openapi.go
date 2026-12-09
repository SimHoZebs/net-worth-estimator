package api

import (
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// waypointSchemaNamer wraps huma's default registry naming and strips
// characters the OpenAPI Components Object forbids. Huma derives generic
// instantiation names from reflection type strings, so
// EvaluationInstance[JsonValue] (JsonValue is an alias for any) would
// otherwise register as "EvaluationInstanceInterface {}", which fails code
// generators. Naming at registration keeps every $ref consistent, so the
// served spec needs no post-processing and wire schemas are unchanged.
func waypointSchemaNamer(t reflect.Type, hint string) string {
	name := huma.DefaultSchemaNamer(t, hint)
	clean := sanitizeOpenAPIComponentKey(name)
	if clean == "" {
		clean = sanitizeOpenAPIComponentKey(hint)
	}
	if clean == "" {
		clean = "Schema"
	}
	return clean
}

func sanitizeOpenAPIComponentKey(name string) string {
	var clean strings.Builder
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			clean.WriteRune(r)
		}
	}
	return clean.String()
}
