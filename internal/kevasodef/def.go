// Package kevasodef turns the api/v1 Agent types into a Kevaso KindDefinition: the schema is read
// from the Go types by reflection (json tags, omitempty = optional), plus a few rules the types
// can't say (enums, the program kind's pattern, options matching the kind). E010 showed one schema
// serves Kevaso and Kubernetes; only the extension keywords differ.
package kevasodef

import (
	"reflect"
	"strings"
	"time"

	"kevaso.com/core/api/meta"
	kv1 "kevaso.com/core/api/v1"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
)

// Name is the KindDefinition's name: PLURAL.GROUP.
const Name = v1.Plural + "." + v1.Group

// Resource is what RBAC rules and the API call the kind (PLURAL.GROUP).
const Resource = Name

// KindDefinition builds the Agent KindDefinition.
func KindDefinition() *kv1.KindDefinition {
	t := reflect.TypeFor[v1.Agent]()
	spec, _ := t.FieldByName("Spec")
	status, _ := t.FieldByName("Status")
	root := kv1.JSONSchema{
		Type:     "object",
		Required: []string{"spec"},
		Properties: map[string]kv1.JSONSchema{
			"spec":   schemaOf(spec.Type, "spec"),
			"status": schemaOf(status.Type, "status"),
		},
	}
	return &kv1.KindDefinition{
		TypeMeta:   meta.TypeMeta{APIVersion: "kevaso/v1", Kind: "KindDefinition"},
		ObjectMeta: meta.ObjectMeta{Name: Name},
		Spec: kv1.KindDefinitionSpec{
			Group:   v1.Group,
			Version: v1.Version,
			Names: kv1.KindNames{
				Kind:       v1.Kind,
				Plural:     v1.Plural,
				Singular:   strings.ToLower(v1.Kind),
				ShortNames: []string{"ag"},
			},
			Scope:        kv1.Namespaced,
			Schema:       root,
			Subresources: &kv1.KindSubresources{Status: &struct{}{}},
			PrinterColumns: []kv1.PrinterColumn{
				{Name: "Program", JSONPath: ".spec.program.kind"},
				{Name: "Phase", JSONPath: ".status.phase"},
				{Name: "Host", JSONPath: ".status.host"},
				{Name: "Workload", JSONPath: ".status.workload.name"},
			},
		},
	}
}

// overrides: what a path needs beyond its Go type.
var overrides = map[string]func(*kv1.JSONSchema){
	"spec.program.kind": func(s *kv1.JSONSchema) {
		s.MinLength, s.MaxLength = ptr[int64](1), ptr[int64](64)
		s.Pattern = "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$"
		s.Description = "The agent program. Open on purpose: known values are claude and grok; a new program adds a value, not a schema change."
	},
	"spec.program": func(s *kv1.JSONSchema) {
		s.Validations = []kv1.ValidationRule{
			{Rule: "!has(self.claude) || self.kind == 'claude'", Message: "claude options need program kind claude"},
			{Rule: "!has(self.grok) || self.kind == 'grok'", Message: "grok options need program kind grok"},
		}
	},
	"spec.program.other": func(s *kv1.JSONSchema) {
		s.Description = "Options for programs this version doesn't know yet; kept as they are."
	},
	"spec.secrets": func(s *kv1.JSONSchema) {
		s.MaxItems = ptr[int64](32)
		s.Validations = []kv1.ValidationRule{{
			Rule:    "self.all(a, self.filter(b, b.name == a.name && (has(b.key) ? b.key : '') == (has(a.key) ? a.key : '')).size() == 1)",
			Message: "a secret and key may be listed once",
		}}
	},
	"spec.secrets[].name": func(s *kv1.JSONSchema) {
		s.MinLength, s.MaxLength = ptr[int64](1), ptr[int64](253)
	},
	"spec.workspace.size": func(s *kv1.JSONSchema) {
		s.Pattern = "^[0-9]+(Mi|Gi|Ti)$"
	},
	"spec.resources.memory": func(s *kv1.JSONSchema) {
		s.Pattern = "^[0-9]+(Mi|Gi|Ti)$"
	},
	"spec.resources.cpu": func(s *kv1.JSONSchema) {
		s.Pattern = "^([0-9]+(\\.[0-9]{1,3})?|[0-9]+m)$"
	},
	"status.phase": func(s *kv1.JSONSchema) {
		s.Enum = []any{string(v1.PhasePending), string(v1.PhaseReady), string(v1.PhaseFailed)}
	},
	"status.message": func(s *kv1.JSONSchema) { s.MaxLength = ptr[int64](2048) },
	"status.sessions[].state": func(s *kv1.JSONSchema) {
		s.Enum = []any{string(v1.SessionRunning), string(v1.SessionIdle), string(v1.SessionNeedsYou),
			string(v1.SessionDone), string(v1.SessionFailed)}
	},
}

var timeType = reflect.TypeFor[time.Time]()

func schemaOf(t reflect.Type, path string) kv1.JSONSchema {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var s kv1.JSONSchema
	switch {
	case t == timeType:
		s.Type = "string"
	case t.Kind() == reflect.Struct:
		s.Type = "object"
		s.Properties = map[string]kv1.JSONSchema{}
		for i := range t.NumField() {
			f := t.Field(i)
			name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" || name == "-" || !f.IsExported() {
				continue
			}
			s.Properties[name] = schemaOf(f.Type, path+"."+name)
			if !strings.Contains(opts, "omitempty") {
				s.Required = append(s.Required, name)
			}
		}
	case t.Kind() == reflect.Map:
		s.Type = "object"
		if t.Elem().Kind() == reflect.Interface {
			s.PreserveUnknown = true
		} else {
			el := schemaOf(t.Elem(), path+"{}")
			s.AdditionalProperties = &el
		}
	case t.Kind() == reflect.Slice:
		s.Type = "array"
		el := schemaOf(t.Elem(), path+"[]")
		s.Items = &el
	case t.Kind() == reflect.String:
		s.Type = "string"
	case t.Kind() == reflect.Bool:
		s.Type = "boolean"
	case t.Kind() >= reflect.Int && t.Kind() <= reflect.Uint64:
		s.Type = "integer"
	case t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64:
		s.Type = "number"
	case t.Kind() == reflect.Interface:
		s.PreserveUnknown = true
	}
	if o, ok := overrides[path]; ok {
		o(&s)
	}
	return s
}

func ptr[T any](v T) *T { return &v }
