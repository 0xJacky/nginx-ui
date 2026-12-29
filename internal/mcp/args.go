package mcp

// GetString safely extracts a string value from the arguments map.
// Returns an empty string if the key doesn't exist or the value is nil.
func GetString(args map[string]any, key string) string {
	if v, ok := args[key]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// GetBool safely extracts a boolean value from the arguments map.
// Returns false if the key doesn't exist or the value is nil.
func GetBool(args map[string]any, key string) bool {
	if v, ok := args[key]; ok && v != nil {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

// GetSlice safely extracts a slice of interface{} from the arguments map.
// Returns nil if the key doesn't exist or the value is nil.
func GetSlice(args map[string]any, key string) []any {
	if v, ok := args[key]; ok && v != nil {
		if s, ok := v.([]any); ok {
			return s
		}
	}
	return nil
}

// GetNodeIDs reads a list of node IDs from the arguments map. ok is false when
// the argument is absent or null, which leaves a stored list as it is; an empty
// list is an answer of its own and clears it.
func GetNodeIDs(args map[string]interface{}, key string) (ids []uint64, ok bool) {
	list := GetSlice(args, key)
	if list == nil {
		return nil, false
	}
	ids = make([]uint64, 0, len(list))
	for _, id := range list {
		if number, isNumber := id.(float64); isNumber {
			ids = append(ids, uint64(number))
		}
	}
	return ids, true
}
