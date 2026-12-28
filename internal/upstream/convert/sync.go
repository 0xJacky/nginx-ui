package convert

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"sync"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/internal/upstream/managed"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"
	"github.com/samber/lo"
	"github.com/uozi-tech/cosy/logger"
)

// pendingSyncs tracks the background replications started by Convert so
// callers that swap global settings (tests) can wait for them first.
var pendingSyncs sync.WaitGroup

// WaitForSync blocks until every background replication started by Convert
// has returned.
func WaitForSync() {
	pendingSyncs.Wait()
}

// SyncResult is the notification payload of a remote conversion.
type SyncResult struct {
	StatusCode int    `json:"status_code"`
	Node       string `json:"node"`
	Site       string `json:"site"`
	Upstream   string `json:"upstream"`
	Response   gin.H  `json:"response"`
}

func newSyncResult(node string, req Request, resp *resty.Response) *SyncResult {
	result := &SyncResult{
		StatusCode: resp.StatusCode(),
		Node:       node,
		Site:       req.Site,
		Upstream:   req.Upstream,
	}
	if err := json.Unmarshal(resp.Body(), &result.Response); err != nil {
		logger.Error(err)
	}
	return result
}

// siteSyncNodes returns the enabled nodes the site is replicated to, and the
// IDs of all its nodes, including the disabled ones. A site without a database
// record has none.
func siteSyncNodes(p *plan) (enabled []*model.Node, nodeIDs []uint64) {
	s := query.Site
	found, err := s.Where(s.Path.Eq(p.sitePath)).Preload(s.Namespace).Limit(1).Find()
	if err != nil || len(found) == 0 {
		return nil, nil
	}
	syncNodeIDs := found[0].SyncNodeIDs
	if found[0].Namespace != nil {
		syncNodeIDs = lo.Union(syncNodeIDs, found[0].Namespace.SyncNodeIds)
	}

	n := query.Node
	nodes, err := n.Where(n.ID.In(syncNodeIDs...)).Find()
	if err != nil {
		logger.Error(err)
		return nil, nil
	}
	for _, node := range nodes {
		nodeIDs = append(nodeIDs, node.ID)
		if node.Enabled {
			enabled = append(enabled, node)
		}
	}
	return enabled, nodeIDs
}

// startSync mirrors the conversion. Nodes that receive the site run the same
// conversion themselves: pushing the two files one after the other would fail
// on the node, because in between the upstream is either defined twice or not
// at all. Nodes that only receive conf.d get the new group file, as a
// managed upstream save would send it.
//
// The nodes of the site also become sync targets of the group, so later changes
// to it reach the nodes that got it here. A disabled node becomes one as well,
// so it receives the group when it is saved after the node is enabled again.
//
// A conversion another node replicated here is not mirrored again: that node
// already reached every target, and mirroring it back would loop.
func startSync(ctx context.Context, p *plan, cfg *model.Config, userName string) {
	if nodeauth.IsReplicated(ctx) {
		logger.Infof("Skipping upstream conversion sync for a replicated change: site=%q upstream=%q", p.siteName, p.mirror.Upstream)
		return
	}

	nodes, nodeIDs := siteSyncNodes(p)

	if err := managed.AddSyncTargets(cfg, nodeIDs); err != nil {
		logger.Error(err)
	}

	if err := config.SyncToRemoteServerExcept(ctx, cfg, userName, nodeIDs); err != nil {
		logger.Error(err)
	}

	// The nodes convert with the same zone choice as this one.
	req := p.mirror
	for _, node := range nodes {
		pendingSyncs.Add(1)
		go func(node *model.Node) {
			defer pendingSyncs.Done()
			defer func() {
				if err := recover(); err != nil {
					buf := make([]byte, 1024)
					runtime.Stack(buf, false)
					logger.Errorf("%s\n%s", err, buf)
				}
			}()
			syncConvert(node, req)
		}(node)
	}
}

func syncConvert(node *model.Node, req Request) {
	client := nodeauth.NewRestyClient(node)
	client.SetBaseURL(node.URL)
	resp, err := client.R().SetBody(req).Post("/api/upstream/convert")
	if err != nil {
		logger.Errorf("Remote upstream conversion request failed: site=%q upstream=%q node=%q error=%v",
			req.Site, req.Upstream, node.Name, err)
		notification.Error("Convert Remote Upstream Error", err.Error(), nil)
		return
	}
	result := newSyncResult(node.Name, req, resp)
	if resp.StatusCode() != http.StatusOK {
		logger.Errorf("Remote upstream conversion rejected: site=%q upstream=%q node=%q status=%d",
			req.Site, req.Upstream, node.Name, resp.StatusCode())
		notification.Error("Convert Remote Upstream Error",
			"Convert upstream %{upstream} of site %{site} on %{node} failed", result)
		return
	}
	notification.Success("Convert Remote Upstream Success",
		"Convert upstream %{upstream} of site %{site} on %{node} successfully", result)
}
