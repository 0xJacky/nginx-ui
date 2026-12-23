package clustersync

import (
	"context"
	"fmt"
	"path"
	"slices"
	"sort"

	"github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy/logger"
)

// passwordFileItem replicates the managed password files a set of sites uses.
// It goes ahead of the sites: Nginx starts without the file, but answers 403
// to every request until it is there.
func passwordFileItem(slugs []string) (item, bool) {
	if len(slugs) == 0 {
		return item{}, false
	}
	contents, err := basic_auth.ReadFiles(slugs)
	if err != nil {
		logger.Errorf("Password files left out of the sync: %v", err)
	}
	if len(contents) == 0 {
		return item{}, false
	}
	files := passwordConfigFiles(contents)
	return newConfigBatchItem(fmt.Sprintf("password files (%d)", len(files)), files, true, true), true
}

func passwordConfigFiles(contents map[string]string) []ConfigFile {
	files := make([]ConfigFile, 0, len(contents))
	for rel, content := range contents {
		files = append(files, ConfigFile{BaseDir: path.Dir(rel), Name: path.Base(rel), Content: content})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files
}

// usedPasswordFiles returns the managed password files the given files use,
// themselves or through the files they include.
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

// PushPasswordFiles replicates managed password files to the nodes and waits
// for the first attempt. A node that cannot be updated is reported in a
// notification and tried again in the background.
func PushPasswordFiles(ctx context.Context, slugs []string, nodeIDs []uint64) error {
	// A site may name a file that does not exist here. A copy the node has of
	// its own is left alone then.
	slugs = slices.DeleteFunc(slices.Clone(slugs), func(slug string) bool {
		exists, err := nginx.EntryExists(basic_auth.FilePath(slug))
		return err == nil && !exists
	})
	return passwordPushes.push(ctx, slugs, nodeIDs)
}

// PushPasswordFilesToNodes replicates the managed password files a site uses
// before the site itself is pushed. Failures are logged.
func PushPasswordFilesToNodes(content string, nodes []*model.Node) {
	if len(nodes) == 0 {
		return
	}
	slugs := basic_auth.Slugs(content)
	if len(slugs) == 0 {
		return
	}
	ids := make([]uint64, 0, len(nodes))
	for _, node := range nodes {
		ids = append(ids, node.ID)
	}
	if err := PushPasswordFiles(context.Background(), slugs, ids); err != nil {
		logger.Errorf("Pushing password files to remote nodes failed: %v", err)
	}
}
