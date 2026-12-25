package stream

import (
	"context"
	"encoding/json"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"
	"github.com/samber/lo"
	"github.com/uozi-tech/cosy/logger"
)

// getSyncData returns the enabled nodes and namespace metadata that need to be synchronized by stream name.
// A change that another node replicated here has no targets: the node where
// it was made already fanned it out, and forwarding it again would loop.
func getSyncData(ctx context.Context, name string) (nodes []*model.Node, postSyncAction, namespaceName string) {
	if nodeauth.IsReplicated(ctx) {
		logger.Infof("Skipping stream sync for a replicated change: stream=%q", name)
		return
	}

	configFilePath, err := ResolveAvailablePath(name)
	if err != nil {
		logger.Error(err)
		return
	}

	s := query.Stream
	stream, err := s.Where(s.Path.Eq(configFilePath)).
		Preload(s.Namespace).First()
	if err != nil {
		logger.Error(err)
		return
	}

	syncNodeIds := stream.SyncNodeIDs
	// inherit sync node ids from stream namespace
	if stream.Namespace != nil {
		syncNodeIds = append(syncNodeIds, stream.Namespace.SyncNodeIds...)
		postSyncAction = stream.Namespace.PostSyncAction
		namespaceName = stream.Namespace.Name
	}
	syncNodeIds = lo.Uniq(syncNodeIds)

	n := query.Node
	nodes, err = n.Where(n.ID.In(syncNodeIds...), n.Enabled.Is(true)).Find()
	if err != nil {
		logger.Error(err)
		return
	}
	if len(nodes) < len(syncNodeIds) {
		logger.Infof("Skipping disabled or removed nodes in a stream sync: stream=%q sync_nodes=%v enabled=%d",
			name, syncNodeIds, len(nodes))
	}
	return
}

// getSyncNodes returns the nodes that need to be synchronized by stream name (for backward compatibility)
func getSyncNodes(ctx context.Context, name string) (nodes []*model.Node) {
	nodes, _, _ = getSyncData(ctx, name)
	return
}

type SyncResult struct {
	StatusCode int    `json:"status_code"`
	Node       string `json:"node"`
	Name       string `json:"name"`
	NewName    string `json:"new_name,omitempty"`
	Response   gin.H  `json:"response"`
	Error      string `json:"error"`
}

func NewSyncResult(node string, siteName string, resp *resty.Response) (s *SyncResult) {
	s = &SyncResult{
		StatusCode: resp.StatusCode(),
		Node:       node,
		Name:       siteName,
	}
	err := json.Unmarshal(resp.Body(), &s.Response)
	if err != nil {
		logger.Error(err)
	}
	return
}

// ApplyState returns what the node reported about a save, or "" when it runs a
// version that does not report it.
func (s *SyncResult) ApplyState() config.ApplyState {
	state, _ := s.Response["apply_state"].(string)
	return config.ApplyState(state)
}

func (s *SyncResult) SetNewName(name string) *SyncResult {
	s.NewName = name
	return s
}

// GetSyncNodes returns the enabled nodes a stream is replicated to.
func GetSyncNodes(name string) []*model.Node {
	return getSyncNodes(context.Background(), name)
}
