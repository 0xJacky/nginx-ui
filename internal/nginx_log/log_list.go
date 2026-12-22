package nginx_log

import (
	"cmp"
	"slices"
)

// typeToInt converts log type string to a sortable integer
// "access" = 0, "error" = 1
func typeToInt(t string) int {
	if t == "access" {
		return 0
	}
	return 1
}

// indexStatusToInt ranks an index status: indexed > indexing > not_indexed.
// Any other status ranks below them.
func indexStatusToInt(status string) int {
	switch status {
	case IndexStatusIndexed:
		return 3
	case IndexStatusIndexing:
		return 2
	case IndexStatusNotIndexed:
		return 1
	}
	return 0
}

// compareWithIndex compares two log entries by key, in ascending order. An
// unknown key compares by name. A log that was never indexed has 0 as its
// time, size and count, so it is the smallest value of these columns.
func compareWithIndex(a, b *NginxLogWithIndex, key string) int {
	switch key {
	case "type":
		return cmp.Compare(typeToInt(a.Type), typeToInt(b.Type))
	case "index_status":
		return cmp.Compare(indexStatusToInt(a.IndexStatus), indexStatusToInt(b.IndexStatus))
	case "last_indexed":
		return cmp.Compare(a.LastIndexed, b.LastIndexed)
	case "last_size":
		return cmp.Compare(a.LastSize, b.LastSize)
	case "document_count":
		return cmp.Compare(a.DocumentCount, b.DocumentCount)
	default:
		return cmp.Compare(a.Name, b.Name)
	}
}

// SortWithIndex sorts a list of NginxLogWithIndex entries in place by the
// specified key, descending when order is "desc" and ascending otherwise.
// Supported keys: "type", "name", "index_status", "last_indexed", "last_size", "document_count"
// Entries with equal values are listed by name and then path, A to Z in both
// directions.
func SortWithIndex(key string, order string, configs []*NginxLogWithIndex) []*NginxLogWithIndex {
	slices.SortStableFunc(configs, func(a, b *NginxLogWithIndex) int {
		result := compareWithIndex(a, b, key)
		if order == "desc" {
			result = -result
		}
		return cmp.Or(result, cmp.Compare(a.Name, b.Name), cmp.Compare(a.Path, b.Path))
	})
	return configs
}
