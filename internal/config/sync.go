package config

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/uozi-tech/cosy/logger"
)

type SyncConfigPayload struct {
	Name      string `json:"name" binding:"required"`
	BaseDir   string `json:"base_dir"`
	Content   string `json:"content" binding:"notrim"`
	Overwrite bool   `json:"overwrite"`
}

// isReplicatedChange reports whether ctx carries a change another node
// replicated here. The node where it was made already fanned it out, so it is
// applied locally only; forwarding it again would loop between the nodes.
func isReplicatedChange(ctx context.Context, path string) bool {
	if !nodeauth.IsReplicated(ctx) {
		return false
	}
	logger.Infof("Skipping config sync for a replicated change: path=%q", path)
	return true
}

// enabledSyncNodes returns the enabled nodes among syncNodeIds. A disabled node
// is only left out of this sync and stays a stored sync target.
func enabledSyncNodes(path string, syncNodeIds []uint64) []*model.Node {
	syncNodeIds = lo.Uniq(syncNodeIds)
	q := query.Node
	nodes, err := q.Where(q.ID.In(syncNodeIds...), q.Enabled.Is(true)).Find()
	if err != nil {
		logger.Error(err)
		return nil
	}
	if len(nodes) < len(syncNodeIds) {
		logger.Infof("Skipping disabled or removed nodes in a config sync: path=%q sync_nodes=%v enabled=%d",
			path, syncNodeIds, len(nodes))
	}
	return nodes
}

func SyncToRemoteServer(ctx context.Context, c *model.Config, userName string) (err error) {
	return SyncToRemoteServerExcept(ctx, c, userName, nil)
}

// SyncToRemoteServerExcept replicates the file like SyncToRemoteServer but
// leaves out the nodes in skipNodeIDs, which the caller updates another way.
func SyncToRemoteServerExcept(ctx context.Context, c *model.Config, userName string, skipNodeIDs []uint64) (err error) {
	if c == nil || c.Filepath == "" || isReplicatedChange(ctx, c.Filepath) {
		return
	}

	// A file below a deployed directory inherits the directory targets, so the
	// whole tree keeps replicating without configuring every file separately.
	syncNodeIds, syncOverwrite := EffectiveSyncTargets(c)
	syncNodeIds = lo.Without(syncNodeIds, skipNodeIDs...)
	if len(syncNodeIds) == 0 {
		return
	}

	nginxConfPath := nginx.GetConfPath()
	if !nginx.IsUnderDirectory(c.Filepath, nginxConfPath) {
		return e.NewWithParams(50006, ErrPathIsNotUnderTheNginxConfDir.Error(), c.Filepath, nginxConfPath)
	}

	configBytes, err := nginx.ReadFile(c.Filepath)
	if err != nil {
		return
	}

	payload := &SyncConfigPayload{
		Name:      c.Name,
		BaseDir:   strings.ReplaceAll(filepath.Dir(c.Filepath), nginx.GetConfPath(), ""),
		Content:   string(configBytes),
		Overwrite: syncOverwrite,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return
	}

	isServiceToken := mcp.IsServiceTokenContext(ctx)
	for _, node := range enabledSyncNodes(c.Filepath, syncNodeIds) {
		go func() {
			err := payload.deploy(node, c, payloadBytes, userName, isServiceToken)
			if err != nil {
				logger.Error(err)
				notification.Error("Sync Config Error", err.Error(), nil)
			}
		}()
	}

	return
}

func SyncRenameOnRemoteServer(ctx context.Context, origPath, newPath string, syncNodeIds []uint64) (err error) {
	if origPath == "" || newPath == "" || len(syncNodeIds) == 0 || isReplicatedChange(ctx, origPath) {
		return
	}

	nginxConfPath := nginx.GetConfPath()
	if !nginx.IsUnderDirectory(origPath, nginxConfPath) {
		return e.NewWithParams(50006, ErrPathIsNotUnderTheNginxConfDir.Error(), origPath, nginxConfPath)
	}

	if !nginx.IsUnderDirectory(newPath, nginxConfPath) {
		return e.NewWithParams(50006, ErrPathIsNotUnderTheNginxConfDir.Error(), newPath, nginxConfPath)
	}

	payload := &RenameConfigPayload{
		Filepath:    origPath,
		NewFilepath: newPath,
	}

	isServiceToken := mcp.IsServiceTokenContext(ctx)
	for _, node := range enabledSyncNodes(origPath, syncNodeIds) {
		go func() {
			err := payload.rename(node, isServiceToken)
			if err != nil {
				logger.Error(err)
				notification.Error("Rename Remote Config Error", err.Error(), nil)
			}
		}()
	}

	return
}

type SyncNotificationPayload struct {
	StatusCode int    `json:"status_code"`
	ConfigName string `json:"config_name"`
	NodeName   string `json:"node_name"`
	UserName   string `json:"user_name,omitempty"`
	Response   string `json:"response"`
}

func (p *SyncConfigPayload) deploy(node *model.Node, c *model.Config, payloadBytes []byte, userName string, isServiceToken bool) (err error) {
	if isServiceToken {
		if err = nodeauth.RequireConfigDataDirProtection(mcp.WithServiceToken(context.Background()), node); err != nil {
			return err
		}
	}
	client, err := nodeauth.NewHTTPClient(node, 0)
	if err != nil {
		return
	}
	target := "/api/configs"
	if isServiceToken {
		target += "?" + nodeauth.ProxyServiceTokenQuery + "=1"
	}
	url, err := node.GetUrl(target)
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}

	notificationPayload := &SyncNotificationPayload{
		StatusCode: resp.StatusCode,
		ConfigName: c.Name,
		NodeName:   node.Name,
		UserName:   userName,
		Response:   string(respBody),
	}

	if resp.StatusCode != http.StatusOK {
		notification.Error("Sync Config Error", syncConfigErrorContent(userName), notificationPayload)
		return
	}

	notification.Success("Sync Config Success", syncConfigSuccessContent(userName), notificationPayload)

	return
}

// syncConfigSuccessContent and syncConfigErrorContent are kept separate so the
// notification extractor pairs every message with the right notification title.
func syncConfigSuccessContent(userName string) string {
	if userName == "" {
		return "Sync config %{config_name} to %{node_name} successfully"
	}
	return "User %{user_name} synced config %{config_name} to %{node_name} successfully"
}

func syncConfigErrorContent(userName string) string {
	if userName == "" {
		return "Sync config %{config_name} to %{node_name} failed"
	}
	return "User %{user_name} failed to sync config %{config_name} to %{node_name}"
}

type RenameConfigPayload struct {
	Filepath    string `json:"filepath"`
	NewFilepath string `json:"new_filepath"`
}

type SyncRenameNotificationPayload struct {
	StatusCode int    `json:"status_code"`
	OrigPath   string `json:"orig_path"`
	NewPath    string `json:"new_path"`
	NodeName   string `json:"node_name"`
	Response   string `json:"response"`
}

func (p *RenameConfigPayload) rename(node *model.Node, isServiceToken bool) (err error) {
	// handle rename
	if p.NewFilepath == "" || p.Filepath == p.NewFilepath {
		return
	}
	if isServiceToken {
		if err = nodeauth.RequireConfigDataDirProtection(mcp.WithServiceToken(context.Background()), node); err != nil {
			return err
		}
	}

	client, err := nodeauth.NewHTTPClient(node, 0)
	if err != nil {
		return err
	}

	payloadBytes, err := json.Marshal(gin.H{
		"base_path": strings.ReplaceAll(filepath.Dir(p.Filepath), nginx.GetConfPath(), ""),
		"orig_name": filepath.Base(p.Filepath),
		"new_name":  filepath.Base(p.NewFilepath),
	})
	if err != nil {
		return
	}
	target := "/api/config_rename"
	if isServiceToken {
		target += "?" + nodeauth.ProxyServiceTokenQuery + "=1"
	}
	url, err := node.GetUrl(target)
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}

	notificationPayload := &SyncRenameNotificationPayload{
		StatusCode: resp.StatusCode,
		OrigPath:   p.Filepath,
		NewPath:    p.NewFilepath,
		NodeName:   node.Name,
		Response:   string(respBody),
	}

	if resp.StatusCode != http.StatusOK {
		notification.Error("Rename Remote Config Error", "Rename %{orig_path} to %{new_path} on %{node_name} failed", notificationPayload)
		return
	}

	notification.Success("Rename Remote Config Success", "Rename %{orig_path} to %{new_path} on %{node_name} successfully", notificationPayload)

	return
}

func SyncDeleteOnRemoteServer(ctx context.Context, deletePath string, syncNodeIds []uint64) (err error) {
	if deletePath == "" || len(syncNodeIds) == 0 || isReplicatedChange(ctx, deletePath) {
		return
	}

	nginxConfPath := nginx.GetConfPath()
	if !nginx.IsUnderDirectory(deletePath, nginxConfPath) {
		return e.NewWithParams(50006, ErrPathIsNotUnderTheNginxConfDir.Error(), deletePath, nginxConfPath)
	}

	payload := &DeleteConfigPayload{
		Filepath: deletePath,
	}

	for _, node := range enabledSyncNodes(deletePath, syncNodeIds) {
		go func() {
			err := payload.delete(node)
			if err != nil {
				logger.Error(err)
				notification.Error("Delete Remote Config Error", err.Error(), nil)
			}
		}()
	}

	return
}

type DeleteConfigPayload struct {
	Filepath string `json:"filepath"`
}

type SyncDeleteNotificationPayload struct {
	StatusCode int    `json:"status_code"`
	Path       string `json:"path"`
	NodeName   string `json:"node_name"`
	Response   string `json:"response"`
}

func (p *DeleteConfigPayload) delete(node *model.Node) (err error) {
	client, err := nodeauth.NewHTTPClient(node, 0)
	if err != nil {
		return err
	}

	payloadBytes, err := json.Marshal(gin.H{
		"base_path": strings.ReplaceAll(filepath.Dir(p.Filepath), nginx.GetConfPath(), ""),
		"name":      filepath.Base(p.Filepath),
	})
	if err != nil {
		return
	}

	url, err := node.GetUrl("/api/config_delete")
	if err != nil {
		return
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}

	notificationPayload := &SyncDeleteNotificationPayload{
		StatusCode: resp.StatusCode,
		Path:       p.Filepath,
		NodeName:   node.Name,
		Response:   string(respBody),
	}

	if resp.StatusCode != http.StatusOK {
		notification.Error("Delete Remote Config Error", "Delete %{path} on %{node_name} failed", notificationPayload)
		return
	}

	notification.Success("Delete Remote Config Success", "Delete %{path} on %{node_name} successfully", notificationPayload)

	return
}
