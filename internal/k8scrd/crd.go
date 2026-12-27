// Package k8scrd builds the Agent CustomResourceDefinition straight from the api/v1 Go types, so the
// CRD can never drift from them. `go run ./internal/k8scrd/gen` writes it to deploy/kubernetes/crd.yaml.
//
// Schema rules, read off the types by reflection:
//   - a field without `omitempty` is required;
//   - map[string]any keeps unknown fields (program options for programs this version doesn't know);
//   - time.Time is a date-time string.
package k8scrd

import (
	"reflect"
	"slices"
	"strings"
	"time"

	apiextv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
)

// Name is the CRD's object name: <plural>.<group>.
const Name = v1.Plural + "." + v1.Group

func CRD() *apiextv1.CustomResourceDefinition {
	return &apiextv1.CustomResourceDefinition{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apiextensions.k8s.io/v1", Kind: "CustomResourceDefinition"},
		ObjectMeta: metav1.ObjectMeta{Name: Name},
		Spec: apiextv1.CustomResourceDefinitionSpec{
			Group: v1.Group,
			Scope: apiextv1.NamespaceScoped,
			Names: apiextv1.CustomResourceDefinitionNames{
				Kind:       v1.Kind,
				ListKind:   v1.Kind + "List",
				Plural:     v1.Plural,
				Singular:   "agent",
				ShortNames: []string{"ag"},
				Categories: []string{"askshalom"},
			},
			Versions: []apiextv1.CustomResourceDefinitionVersion{{
				Name:    v1.Version,
				Served:  true,
				Storage: true,
				Schema: &apiextv1.CustomResourceValidation{OpenAPIV3Schema: &apiextv1.JSONSchemaProps{
					Type:     "object",
					Required: []string{"spec"},
					Properties: map[string]apiextv1.JSONSchemaProps{
						"apiVersion": {Type: "string"},
						"kind":       {Type: "string"},
						"metadata":   {Type: "object"},
						"spec":       schemaOf(reflect.TypeFor[v1.AgentSpec]()),
						"status":     schemaOf(reflect.TypeFor[v1.AgentStatus]()),
					},
				}},
				Subresources: &apiextv1.CustomResourceSubresources{Status: &apiextv1.CustomResourceSubresourceStatus{}},
				AdditionalPrinterColumns: []apiextv1.CustomResourceColumnDefinition{
					{Name: "Program", Type: "string", JSONPath: ".spec.program.kind"},
					{Name: "Phase", Type: "string", JSONPath: ".status.phase"},
					{Name: "Host", Type: "string", JSONPath: ".status.host"},
					{Name: "Age", Type: "date", JSONPath: ".metadata.creationTimestamp"},
				},
			}},
		},
	}
}

var timeType = reflect.TypeFor[time.Time]()

func schemaOf(t reflect.Type) apiextv1.JSONSchemaProps {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case t == timeType:
		return apiextv1.JSONSchemaProps{Type: "string", Format: "date-time"}
	case t.Kind() == reflect.String:
		return apiextv1.JSONSchemaProps{Type: "string"}
	case t.Kind() == reflect.Bool:
		return apiextv1.JSONSchemaProps{Type: "boolean"}
	case t.Kind() >= reflect.Int && t.Kind() <= reflect.Uint64:
		return apiextv1.JSONSchemaProps{Type: "integer"}
	case t.Kind() == reflect.Slice:
		items := schemaOf(t.Elem())
		return apiextv1.JSONSchemaProps{Type: "array", Items: &apiextv1.JSONSchemaPropsOrArray{Schema: &items}}
	case t.Kind() == reflect.Map && t.Elem().Kind() == reflect.Interface:
		keep := true
		return apiextv1.JSONSchemaProps{Type: "object", XPreserveUnknownFields: &keep}
	case t.Kind() == reflect.Map:
		values := schemaOf(t.Elem())
		return apiextv1.JSONSchemaProps{Type: "object", AdditionalProperties: &apiextv1.JSONSchemaPropsOrBool{Allows: true, Schema: &values}}
	case t.Kind() == reflect.Struct:
		return structSchema(t)
	}
	panic("k8scrd: no schema for Go type " + t.String())
}

func structSchema(t reflect.Type) apiextv1.JSONSchemaProps {
	s := apiextv1.JSONSchemaProps{Type: "object", Properties: map[string]apiextv1.JSONSchemaProps{}}
	for f := range t.Fields() {
		name, omitempty := jsonName(f)
		if name == "" {
			continue
		}
		s.Properties[name] = schemaOf(f.Type)
		if !omitempty {
			s.Required = append(s.Required, name)
		}
	}
	return s
}

// jsonName reads the field's json tag: its name ("" when skipped) and whether it is omitempty.
func jsonName(f reflect.StructField) (string, bool) {
	tag := f.Tag.Get("json")
	if tag == "-" || !f.IsExported() {
		return "", false
	}
	name, opts, _ := strings.Cut(tag, ",")
	if name == "" {
		name = f.Name
	}
	return name, slices.Contains(strings.Split(opts, ","), "omitempty")
}
