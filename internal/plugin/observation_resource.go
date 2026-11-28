package plugin

import (
	"encoding/json"
	"strings"
)

func validObservationResourceValue(value string) bool {
	return validAccessIdentity(value) && value != "*"
}

func observerRuleResource(spec ObserverSpec, resource string) bool {
	if resource == "*" {
		return true
	}
	base := spec.Plugin + "." + spec.Event
	if spec.ResourceField == "" {
		return resource == base
	}
	value, ok := strings.CutPrefix(resource, base+":")
	return ok && validObservationResourceValue(value)
}

// A resource-scoped observer must match the source manifest field exactly.
// Only the durable host path is allowed to deliver these events. The resource
// is derived from the validated envelope, not from an independent selector.
func (r *Registry) observerResourceLocked(request WorkerRequest, spec ObserverSpec) (string, error) {
	base := spec.Plugin + "." + spec.Event
	source := request.durableHostSource
	if source == nil {
		if spec.ResourceField != "" {
			return "", ErrGrantDenied
		}
		return base, nil
	}
	registered, ok := r.registered[source.PluginID+"@"+source.Version]
	if !ok || source.PluginID != spec.Plugin {
		return "", ErrGrantDenied
	}
	for _, event := range registered.Manifest.Events {
		if event.Name != spec.Event || event.Source != "host" {
			continue
		}
		if event.ResourceField != spec.ResourceField {
			return "", ErrGrantDenied
		}
		if event.ResourceField == "" {
			return base, nil
		}
		if !request.requireAccessPolicy || !r.accessInstalledLocked(request.ProjectID) {
			return "", ErrActorDenied
		}
		var envelope Observation
		var fields map[string]json.RawMessage
		var value string
		if json.Unmarshal(request.Payload, &envelope) != nil || json.Unmarshal(envelope.Payload, &fields) != nil ||
			json.Unmarshal(fields[event.ResourceField], &value) != nil || !validObservationResourceValue(value) {
			return "", ErrInvalidWorkerRequest
		}
		return base + ":" + value, nil
	}
	return "", ErrGrantDenied
}
