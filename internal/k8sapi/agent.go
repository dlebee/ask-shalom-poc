// Package k8sapi is the Agent as a Kubernetes object: Kubernetes metadata around the platform-neutral
// spec and status of api/v1, which stay the single source of the schema.
package k8sapi

import (
	"encoding/json"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
)

var GroupVersion = schema.GroupVersion{Group: v1.Group, Version: v1.Version}

// AddToScheme registers Agent and AgentList, for controller-runtime clients and managers.
func AddToScheme(s *runtime.Scheme) error {
	s.AddKnownTypes(GroupVersion, &Agent{}, &AgentList{})
	metav1.AddToGroupVersion(s, GroupVersion)
	return nil
}

type Agent struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   v1.AgentSpec   `json:"spec"`
	Status v1.AgentStatus `json:"status,omitempty"`
}

type AgentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Agent `json:"items"`
}

// FromV1 turns the platform-neutral Agent into the Kubernetes object.
func FromV1(a v1.Agent) *Agent {
	return &Agent{
		TypeMeta: metav1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.Kind},
		ObjectMeta: metav1.ObjectMeta{
			Name:            a.Metadata.Name,
			Namespace:       a.Metadata.Namespace,
			Labels:          a.Metadata.Labels,
			Annotations:     a.Metadata.Annotations,
			ResourceVersion: a.Metadata.ResourceVersion,
		},
		Spec:   a.Spec,
		Status: a.Status,
	}
}

// V1 turns the Kubernetes object back into the platform-neutral Agent.
func (a *Agent) V1() v1.Agent {
	return v1.Agent{
		APIVersion: v1.APIVersion,
		Kind:       v1.Kind,
		Metadata: v1.ObjectMeta{
			Name:            a.Name,
			Namespace:       a.Namespace,
			Labels:          a.Labels,
			Annotations:     a.Annotations,
			ResourceVersion: a.ResourceVersion,
		},
		Spec:   a.Spec,
		Status: a.Status,
	}
}

// DeepCopy goes through JSON: api/v1 is plain Go (no generated deep-copy code), and Program.Other
// holds arbitrary JSON anyway. Plenty fast for one object per reconcile.
func (a *Agent) DeepCopy() *Agent {
	out := &Agent{}
	jsonCopy(a, out)
	return out
}

func (a *Agent) DeepCopyObject() runtime.Object { return a.DeepCopy() }

func (l *AgentList) DeepCopyObject() runtime.Object {
	out := &AgentList{}
	jsonCopy(l, out)
	return out
}

func jsonCopy(in, out any) {
	b, err := json.Marshal(in)
	if err != nil {
		panic(err) // only plain data types: cannot fail
	}
	if err := json.Unmarshal(b, out); err != nil {
		panic(err)
	}
}
