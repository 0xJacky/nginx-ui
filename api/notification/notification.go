package notification

import (
	"net/http"

	"github.com/0xJacky/Nginx-UI/api"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
)

func Get(c *gin.Context) {
	n := query.Notification

	id := cast.ToUint64(c.Param("id"))

	data, err := n.FirstByID(id)

	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		data = redactNotification(data)
	}

	c.JSON(http.StatusOK, data)
}

// redactNotification hides the secrets of the URLs in the details. New site
// alerts are stored without them, older ones are not.
func redactNotification(data *model.Notification) *model.Notification {
	if details, ok := data.Details.(map[string]any); ok {
		internalmcp.RedactNotificationDetails(details)
	}
	return data
}

func GetList(c *gin.Context) {
	core := cosy.Core[model.Notification](c).SetEqual("type")
	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		core.SetTransformer(redactNotification)
	}
	api.SortableColumns(core, "type", "created_at", "updated_at").PagingList()
}

func Destroy(c *gin.Context) {
	cosy.Core[model.Notification](c).Destroy()
}

func DestroyAll(c *gin.Context) {
	db := model.UseDB()
	// remove all records
	err := db.Exec("DELETE FROM notifications").Error

	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	// reset auto increment
	err = db.Exec("UPDATE sqlite_sequence SET seq = 0 WHERE name = 'notifications';").Error

	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "ok",
	})
}
