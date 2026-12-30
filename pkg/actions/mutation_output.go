package actions

// MutationOutput builds the persisted output object for write TAs that mutate a
// single target. Fields use snake_case; this map is serialized verbatim to
// output.json and shown by the CLI after sync runs.
//
// Required semantics: kind (logical type), name (primary identifier), action
// (what the TA did, snake_case verb), status (observed state). namespace is
// set for namespaced Kubernetes resources; omit for AWS.
func MutationOutput(kind, name, action, status, namespace string, extra map[string]any) map[string]any {
	out := map[string]any{
		"kind":   kind,
		"name":   name,
		"action": action,
		"status": status,
	}
	if namespace != "" {
		out["namespace"] = namespace
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}