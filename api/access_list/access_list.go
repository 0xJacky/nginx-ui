package access_list

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	internalaccess "github.com/0xJacky/Nginx-UI/internal/access_list"
	"github.com/0xJacky/Nginx-UI/internal/access_list/replicate"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// accessListItem is a list as the list page shows it.
type accessListItem struct {
	*model.AccessList
	Warnings []internalaccess.Warning `json:"warnings"`
	// UsedBy counts the lists, sites and streams that use the list.
	UsedBy int `json:"used_by"`
	// ApplyState is only set in the response of a save.
	ApplyState config.ApplyState `json:"apply_state,omitempty"`
	*internalaccess.PendingReload
}

// newAccessListItem describes a list together with the reload it waits for.
func newAccessListItem(list *model.AccessList) accessListItem {
	item := accessListItem{AccessList: list, Warnings: internalaccess.Warnings(list)}
	if list.ReloadPending {
		item.PendingReload = internalaccess.CurrentPendingReload()
	}
	return item
}

type accessListPayload struct {
	Name     string             `json:"name" binding:"required,max=100"`
	Slug     string             `json:"slug"`
	Fallback string             `json:"fallback"`
	Rules    []model.AccessRule `json:"rules" binding:"max=1000"`
}

func (p accessListPayload) toModel(id uint64) *model.AccessList {
	rules := make([]model.AccessRule, 0, len(p.Rules))
	for _, rule := range p.Rules {
		rule.Value = strings.TrimSpace(rule.Value)
		rule.Note = strings.TrimSpace(rule.Note)
		if rule.Type == model.AccessRuleRef {
			rule.Value = ""
		} else {
			rule.RefID = 0
		}
		rules = append(rules, rule)
	}
	return &model.AccessList{
		Model:    model.Model{ID: id},
		Name:     p.Name,
		Slug:     strings.TrimSpace(p.Slug),
		Fallback: p.Fallback,
		Rules:    rules,
	}
}

func parseID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		cosy.ErrHandler(c, internalaccess.ErrAccessListNotFound)
		return 0, false
	}
	return id, true
}

// GetAccessLists returns every list. Lists are few, so the whole set is
// returned as one page.
func GetAccessLists(c *gin.Context) {
	lists, err := internalaccess.All()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	usage := map[string]int{}
	for _, ref := range internalaccess.ScanReferences() {
		usage[ref.Slug]++
	}

	items := make([]accessListItem, 0, len(lists))
	for _, l := range lists {
		item := newAccessListItem(l)
		item.UsedBy = usage[l.Slug] + len(internalaccess.DirectDependents(l.ID, lists))
		items = append(items, item)
	}

	c.JSON(http.StatusOK, model.DataList{
		Data: items,
		Pagination: model.Pagination{
			Total:       int64(len(items)),
			PerPage:     len(items),
			CurrentPage: 1,
			TotalPages:  1,
		},
	})
}

// GetAccessList returns one list.
func GetAccessList(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	list, err := internalaccess.Get(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, newAccessListItem(list))
}

// GetAccessListUsage returns the lists, sites and streams that use a list.
func GetAccessListUsage(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	usage, err := internalaccess.UsageOf(id)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, usage)
}

// PreviewAccessList renders a list without saving it.
func PreviewAccessList(c *gin.Context) {
	var json struct {
		accessListPayload
		ID uint64 `json:"id"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}
	content, warnings, err := internalaccess.Preview(json.toModel(json.ID))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"content":  content,
		"warnings": warnings,
	})
}

// CreateAccessList saves a new list.
func CreateAccessList(c *gin.Context) {
	var json accessListPayload
	if !cosy.BindAndValid(c, &json) {
		return
	}
	saveAccessList(c, json.toModel(0), 0)
}

// ModifyAccessList updates a list. The slug is fixed at creation and ignored.
// A client that updates lists often sets min_reload_interval, in seconds, to
// share one reload between the updates of that interval.
func ModifyAccessList(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var json struct {
		accessListPayload
		MinReloadInterval int `json:"min_reload_interval" binding:"min=0,max=3600"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}
	saveAccessList(c, json.toModel(id), time.Duration(json.MinReloadInterval)*time.Second)
}

func saveAccessList(c *gin.Context, list *model.AccessList, minReloadInterval time.Duration) {
	result, err := internalaccess.SaveCoalesced(list, minReloadInterval)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// The nodes reload for every push, so a deferred reload replicates the list
	// when it runs.
	if result.ApplyState != config.ApplyStateReloadPending {
		go replicate.Push(result.Slugs, result.References)
	}

	item := newAccessListItem(result.List)
	item.ApplyState = result.ApplyState
	c.JSON(http.StatusOK, item)
}

// DeleteAccessList removes a list nothing uses.
func DeleteAccessList(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	if err := internalaccess.Delete(id); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}
