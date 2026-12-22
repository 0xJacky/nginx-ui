package managed

import (
	"path/filepath"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/samber/lo"
	"gorm.io/gen/field"
)

// SyncTargets are the nodes a group is replicated to. They are the deploy
// targets of the group's file, the same ones Manage Configs shows for it, so
// there is a single place that stores them.
type SyncTargets struct {
	NodeIDs []uint64 `json:"sync_node_ids"`
	// Overwrite lets a sync replace the file when it exists on the node, which
	// every change after the first one needs.
	Overwrite bool `json:"sync_overwrite"`
}

// SyncState is SyncTargets as reported for a group, together with the nodes
// the file also reaches because a directory above it is deployed to them.
type SyncState struct {
	SyncTargets
	InheritedNodeIDs []uint64 `json:"inherited_sync_node_ids"`
}

// InheritedSyncNodeIDs returns the nodes every group reaches through a
// directory deploy of conf.d or of a directory above it.
func InheritedSyncNodeIDs() []uint64 {
	nodeIDs, _ := config.InheritedSyncTargets(filepath.Join(Dir(), FileName("new")))
	return nonNil(nodeIDs)
}

// syncState reads the deploy targets of the group file at path.
func syncState(path string) (*SyncState, error) {
	q := query.Config
	records, err := q.Where(q.Filepath.Eq(path)).Limit(1).Find()
	if err != nil {
		return nil, err
	}

	state := &SyncState{}
	if len(records) > 0 {
		state.NodeIDs = records[0].SyncNodeIds
		state.Overwrite = records[0].SyncOverwrite
	}
	state.NodeIDs = nonNil(state.NodeIDs)
	inherited, _ := config.InheritedSyncTargets(path)
	state.InheritedNodeIDs = nonNil(inherited)
	return state, nil
}

// syncRecord returns the config record of the group file, creating it when it
// is missing, with targets in place of the stored ones. Nothing but the record
// itself is stored yet; see saveSyncTargets.
func syncRecord(path string, targets *SyncTargets) (*model.Config, error) {
	q := query.Config
	cfg, err := q.Assign(field.Attrs(&model.Config{
		Filepath: path,
		Name:     filepath.Base(path),
	})).Where(q.Filepath.Eq(path)).FirstOrCreate()
	if err != nil {
		return nil, err
	}
	cfg.SyncNodeIds = lo.Uniq(targets.NodeIDs)
	cfg.SyncOverwrite = targets.Overwrite
	return cfg, nil
}

func saveSyncTargets(cfg *model.Config) error {
	q := query.Config
	_, err := q.Where(q.ID.Eq(cfg.ID)).
		Select(q.SyncNodeIds, q.SyncOverwrite).
		Updates(&model.Config{
			SyncNodeIds:   cfg.SyncNodeIds,
			SyncOverwrite: cfg.SyncOverwrite,
		})
	return err
}

// AddSyncTargets makes nodeIDs deploy targets of the group file cfg records,
// next to the ones it has. Later changes to the group replace the file on the
// nodes, so the overwrite switch goes on with them.
func AddSyncTargets(cfg *model.Config, nodeIDs []uint64) error {
	if len(nodeIDs) == 0 {
		return nil
	}
	cfg.SyncNodeIds = lo.Union(cfg.SyncNodeIds, nodeIDs)
	cfg.SyncOverwrite = true
	return saveSyncTargets(cfg)
}

func nonNil(nodeIDs []uint64) []uint64 {
	if nodeIDs == nil {
		return []uint64{}
	}
	return nodeIDs
}
