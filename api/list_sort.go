package api

import (
	"slices"

	"github.com/uozi-tech/cosy"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SortableColumns names the fields a cosy list can be sorted by. cosy
// otherwise sorts by any column of the model that sort_by names.
//
// A list keeps sorting by its id and by the fields given, as the request names
// them. Any other sort_by is not an error: the list keeps its default order,
// newest first, whatever order asks for. Call it after the scopes that order
// the list on their own, so the default order comes after theirs.
func SortableColumns[T any](core *cosy.Ctx[T], fields ...string) *cosy.Ctx[T] {
	sortBy := core.Query("sort_by")
	if sortBy == "" || sortBy == "id" || slices.Contains(fields, sortBy) {
		return core
	}
	return core.WithoutSortOrder().GormScope(func(tx *gorm.DB) *gorm.DB {
		return tx.Order(clause.OrderByColumn{Column: clause.Column{Table: clause.CurrentTable, Name: "id"}, Desc: true})
	})
}
