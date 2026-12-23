package nginx_log

import (
	"cmp"
	"slices"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/indexer"
)

// typeToInt converts log type string to a sortable integer
// "access" = 0, "error" = 1
func typeToInt(t string) int {
	if t == "access" {
		return 0
	}
	return 1
}

// indexStatusOrder lists the index statuses in ascending sort order: failed
// logs first, then by progress from not indexed to indexed.
var indexStatusOrder = []string{
	string(indexer.IndexStatusError),
	string(indexer.IndexStatusNotIndexed),
	string(indexer.IndexStatusQueued),
	string(indexer.IndexStatusIndexing),
	string(indexer.IndexStatusIndexed),
}

// indexStatusToInt ranks an index status by indexStatusOrder. An unknown
// status ranks below all of them.
func indexStatusToInt(status string) int {
	return slices.Index(indexStatusOrder, status)
}

// GetLogGroupsByIndexStatus returns the grouped logs that pass the filters and
// have the given index status, or any status when it is empty. The status is
// compared after grouping: a group has one status for all its files, so a
// filter on the single files would match a status the list does not show.
func GetLogGroupsByIndexStatus(status string, filters ...func(*NginxLogWithIndex) bool) []*NginxLogWithIndex {
	groups := GetAllLogsWithIndexGrouped(filters...)
	if status == "" {
		return groups
	}
	return slices.DeleteFunc(groups, func(group *NginxLogWithIndex) bool {
		return group.IndexStatus != status
	})
}

// compareWithIndex compares two log entries by key, in ascending order. An
// unknown key compares by name. A log that was never indexed has 0 as its
// time, size and count, so it is the smallest value of these columns.
func compareWithIndex(a, b *NginxLogWithIndex, key string) int {
	switch key {
	case "type":
		return cmp.Compare(typeToInt(a.Type), typeToInt(b.Type))
	case "path":
		return cmp.Compare(a.Path, b.Path)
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
// Supported keys: "type", "name", "path", "index_status", "last_indexed", "last_size", "document_count"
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
