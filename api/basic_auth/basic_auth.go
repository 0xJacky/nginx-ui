package basic_auth

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	internalauth "github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// fileView is all a client learns about a password file. Password hashes are
// never part of it.
type fileView struct {
	*model.BasicAuthFile
	Path  string   `json:"path"`
	Users []string `json:"users"`
	// Missing is set when the file is gone from the disk.
	Missing    bool                     `json:"missing"`
	References []internalauth.Reference `json:"references"`
}

func newFileView(file *model.BasicAuthFile, refs []internalauth.Reference) (*fileView, error) {
	users, missing, err := internalauth.Users(file.Slug)
	if err != nil {
		return nil, err
	}
	return &fileView{
		BasicAuthFile: file,
		Path:          internalauth.DirectivePath(file.Slug),
		Users:         users,
		Missing:       missing,
		References:    internalauth.FilterReferences(refs, file.Slug),
	}, nil
}

func parseID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		cosy.ErrHandler(c, internalauth.ErrFileNotFound)
		return 0, false
	}
	return id, true
}

// respond answers with the view of a file. A changed file is also sent to the
// nodes of the sites that use it.
func respond(c *gin.Context, file *model.BasicAuthFile, err error, changed bool) {
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	view, err := newFileView(file, internalauth.ScanReferences())
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if changed {
		go syncFile(file.Slug, view.References)
	}
	c.JSON(http.StatusOK, view)
}

func syncFile(slug string, refs []internalauth.Reference) {
	var nodeIDs []uint64
	for _, ref := range refs {
		for _, node := range site.GetSyncNodes(ref.Site) {
			if !slices.Contains(nodeIDs, node.ID) {
				nodeIDs = append(nodeIDs, node.ID)
			}
		}
	}
	if err := clustersync.PushPasswordFiles(context.Background(), []string{slug}, nodeIDs); err != nil {
		logger.Errorf("Syncing password file %s failed: %v", slug, err)
	}
}

// GetFiles returns every password file. They are few, so the whole set is
// returned as one page.
func GetFiles(c *gin.Context) {
	files, err := internalauth.All()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	refs := internalauth.ScanReferences()
	views := make([]*fileView, 0, len(files))
	for _, file := range files {
		view, err := newFileView(file, refs)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		views = append(views, view)
	}
	c.JSON(http.StatusOK, model.DataList{
		Data: views,
		Pagination: model.Pagination{
			Total:       int64(len(views)),
			PerPage:     len(views),
			CurrentPage: 1,
			TotalPages:  1,
		},
	})
}

// GetFile returns one password file with its user names.
func GetFile(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	file, err := internalauth.Get(id)
	respond(c, file, err, false)
}

// CreateFile creates a password file without users.
func CreateFile(c *gin.Context) {
	var json struct {
		Name       string `json:"name" binding:"required,max=100"`
		Slug       string `json:"slug" binding:"required"`
		HashFormat string `json:"hash_format"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}
	file := &model.BasicAuthFile{Name: json.Name, Slug: strings.TrimSpace(json.Slug), HashFormat: json.HashFormat}
	err := internalauth.Create(file)
	respond(c, file, err, false)
}

// ModifyFile changes the name and the format of new password hashes.
func ModifyFile(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var json struct {
		Name       string `json:"name" binding:"required,max=100"`
		HashFormat string `json:"hash_format"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}
	file, err := internalauth.Update(id, json.Name, json.HashFormat)
	respond(c, file, err, false)
}

// DeleteFile removes a password file no site uses.
func DeleteFile(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	if err := internalauth.Delete(id); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

// AddUser adds a user to a password file.
func AddUser(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var json struct {
		Username string `json:"username" binding:"required"`
		// The password is stored as typed, including outer spaces.
		Password string `json:"password" binding:"required,notrim"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}
	file, err := internalauth.AddUser(id, json.Username, json.Password)
	respond(c, file, err, true)
}

// SetPassword changes the password of a user.
func SetPassword(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var json struct {
		Password string `json:"password" binding:"required,notrim"`
	}
	if !cosy.BindAndValid(c, &json) {
		return
	}
	file, err := internalauth.SetPassword(id, c.Param("username"), json.Password)
	respond(c, file, err, true)
}

// DeleteUser removes a user from a password file.
func DeleteUser(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	file, err := internalauth.DeleteUser(id, c.Param("username"))
	respond(c, file, err, true)
}
