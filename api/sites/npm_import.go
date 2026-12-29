package sites

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/npmimport"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// readNPMUpload reads the database in the "file" field of the form. It answers
// the request itself when that fails.
func readNPMUpload(c *gin.Context) ([]*npmimport.Item, bool) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		cosy.ErrHandler(c, cosy.WrapErrorWithParams(npmimport.ErrUploadMissing, err.Error()))
		return nil, false
	}
	// The database holds passwords, so it is gone when the request is done.
	dir, err := os.MkdirTemp("", "nginx-ui-npm-import-*")
	if err != nil {
		cosy.ErrHandler(c, err)
		return nil, false
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			logger.Error(err)
		}
	}()

	path := filepath.Join(dir, "database.sqlite")
	if err = c.SaveUploadedFile(fileHeader, path); err != nil {
		cosy.ErrHandler(c, err)
		return nil, false
	}
	items, err := npmimport.Read(path)
	if err == nil {
		err = npmimport.MarkExisting(items)
	}
	if err != nil {
		cosy.ErrHandler(c, err)
		return nil, false
	}
	return items, true
}

// PreviewNPMImport shows what an Nginx Proxy Manager database becomes, without
// writing anything.
func PreviewNPMImport(c *gin.Context) {
	if items, ok := readNPMUpload(c); ok {
		c.JSON(http.StatusOK, gin.H{"data": items})
	}
}

// ImportNPM writes the chosen hosts as disabled sites and streams. The database
// is uploaded again, so it never has to be kept between the two requests.
func ImportNPM(c *gin.Context) {
	if items, ok := readNPMUpload(c); ok {
		ids := strings.Split(c.PostForm("ids"), ",")
		c.JSON(http.StatusOK, gin.H{"data": npmimport.Import(c.Request.Context(), items, ids)})
	}
}
