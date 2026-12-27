package kevasodef

import (
	"encoding/json"

	kv1 "kevaso.com/core/api/v1"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
)

// ToAgent reads a Kevaso object of the Agent kind into the api/v1 type, through JSON.
func ToAgent(u *kv1.Unstructured) (v1.Agent, error) {
	var a v1.Agent
	b, err := json.Marshal(u)
	if err != nil {
		return a, err
	}
	return a, json.Unmarshal(b, &a)
}

// FromAgent turns an api/v1 Agent into the object Kevaso stores. Status is left out: only the
// controller writes it, through the status subresource.
func FromAgent(a v1.Agent) (*kv1.Unstructured, error) {
	a.APIVersion, a.Kind = v1.APIVersion, v1.Kind
	a.Status = v1.AgentStatus{}
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	var u kv1.Unstructured
	if err := json.Unmarshal(b, &u); err != nil {
		return nil, err
	}
	delete(u.Fields, "status")
	return &u, nil
}

// SetStatus puts st into u's status field.
func SetStatus(u *kv1.Unstructured, st v1.AgentStatus) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	v, err := kv1.DecodeValue(b)
	if err != nil {
		return err
	}
	u.Fields["status"] = v
	return nil
}
