package enforcement

import "encoding/json"

// Deprecated: not exposed in v2: write a map as JSON with encoding/json. See
// https://github.com/permitio/permit-golang/blob/master/MIGRATION.md#M-checks-11.
func MapToJson(m map[string]interface{}) string {
	json, _ := json.Marshal(m)
	return string(json)
}

func mapToStringMap(m map[string]interface{}) map[string]string {
	result := make(map[string]string)
	for k, v := range m {
		result[k] = v.(string)
	}
	return result
}
