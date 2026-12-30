package actions

import "encoding/json"

// awsSDKToOutputMap serializes an AWS SDK v2 model value using its json tags (camelCase).
// Used for describe TAs that return the full API resource object.
func awsSDKToOutputMap(v any) (map[string]interface{}, error) {
	if v == nil {
		return map[string]interface{}{}, nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}
