// Package replicate pushes changed access lists to the nodes that use them. It
// is separate from access_list because the cluster, site and stream packages it
// needs import that one.
package replicate

import (
	"context"

	"github.com/0xJacky/Nginx-UI/internal/access_list"
	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy/logger"
)

// Init resumes the deferred reload of access lists and replicates the lists it
// makes live.
func Init(ctx context.Context) {
	access_list.InitDeferredReload(ctx, Push)
}

// Push replicates changed list files to the nodes of the sites and streams that
// include them.
func Push(slugs []string, refs []access_list.Reference) {
	seen := map[uint64]bool{}
	var nodeIDs []uint64
	for _, ref := range refs {
		var nodes []*model.Node
		switch ref.Kind {
		case access_list.RefKindSite:
			nodes = site.GetSyncNodes(ref.Name)
		case access_list.RefKindStream:
			nodes = stream.GetSyncNodes(ref.Name)
		}
		for _, node := range nodes {
			if !seen[node.ID] {
				seen[node.ID] = true
				nodeIDs = append(nodeIDs, node.ID)
			}
		}
	}
	if len(nodeIDs) == 0 {
		return
	}
	summary, err := clustersync.PushAccessLists(context.Background(), slugs, nodeIDs)
	if err != nil {
		logger.Errorf("Syncing access lists failed: %v", err)
		return
	}
	if summary.Failed > 0 {
		logger.Errorf("Syncing access lists failed on %d of %d node pushes", summary.Failed, summary.Total)
	}
}
