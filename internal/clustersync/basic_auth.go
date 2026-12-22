package clustersync

import (
	"context"
	"fmt"
	"path"
	"slices"
	"sort"

	"github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy/logger"
)

// passwordFileItem replicates the managed password files a set of sites uses.
// It goes ahead of the sites: Nginx starts without the file, but answers 403
// to every request until it is there.
func passwordFileItem(slugs []string) (item, bool) {
	contents := basic_auth.ReadFiles(slugs)
	if len(contents) == 0 {
		return item{}, false
	}
	files := make([]ConfigFile, 0, len(contents))
	for rel, content := range contents {
		files = append(files, ConfigFile{BaseDir: path.Dir(rel), Name: path.Base(rel), Content: content})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return newConfigBatchItem(fmt.Sprintf("password files (%d)", len(files)), files, true, true), true
}

// usedPasswordFiles returns the managed password files the given files use.
func usedPasswordFiles(files []ConfigFile) []string {
	var slugs []string
	for _, file := range files {
		for _, slug := range basic_auth.Slugs(file.Content) {
			if !slices.Contains(slugs, slug) {
				slugs = append(slugs, slug)
			}
		}
	}
	sort.Strings(slugs)
	return slugs
}

// PushPasswordFiles replicates managed password files to the nodes.
func PushPasswordFiles(ctx context.Context, slugs []string, nodeIDs []uint64) error {
	if len(slugs) == 0 || len(nodeIDs) == 0 {
		return nil
	}
	nodes, err := resolveNodes(nodeIDs)
	if err != nil {
		return err
	}
	pushItem, ok := passwordFileItem(slugs)
	if len(nodes) == 0 || !ok {
		return nil
	}
	if summary := run(ctx, nodes, []item{pushItem}); summary.Failed > 0 {
		return fmt.Errorf("pushing password files failed on %d node(s)", summary.Failed)
	}
	return nil
}

// PushPasswordFilesToNodes replicates the managed password files a site uses
// before the site itself is pushed. Failures are logged.
func PushPasswordFilesToNodes(content string, nodes []*model.Node) {
	if len(nodes) == 0 {
		return
	}
	ids := make([]uint64, 0, len(nodes))
	for _, node := range nodes {
		ids = append(ids, node.ID)
	}
	if err := PushPasswordFiles(context.Background(), basic_auth.Slugs(content), ids); err != nil {
		logger.Errorf("Pushing password files to remote nodes failed: %v", err)
	}
}
