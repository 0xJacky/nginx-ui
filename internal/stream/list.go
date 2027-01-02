package stream

import (
	"context"
	"os"
	"path/filepath"

	"github.com/0xJacky/Nginx-UI/internal/access_list"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/model"
)

// ListOptions represents the options for listing streams
type ListOptions struct {
	Search      string
	Name        string
	Status      string
	OrderBy     string
	Sort        string
	NamespaceID uint64
	// WithholdSecretFiles keeps the search from matching the content of
	// files the caller may not read.
	WithholdSecretFiles bool
	// WithholdDataFiles keeps the search from matching the content of Nginx UI
	// data files for any service token.
	WithholdDataFiles bool
}

// GetStreamConfigs retrieves and processes stream configurations with database integration
func GetStreamConfigs(ctx context.Context, options *ListOptions, streams []*model.Stream) ([]config.Config, error) {
	// Convert to generic options
	genericOptions := &config.GenericListOptions{
		Search:      options.Search,
		Name:        options.Name,
		Status:      options.Status,
		OrderBy:     options.OrderBy,
		Sort:        options.Sort,
		NamespaceID: options.NamespaceID,
		IncludeDirs: false, // Filter out directories for stream configurations

		WithholdSecretFiles: options.WithholdSecretFiles,
		WithholdDataFiles:   options.WithholdDataFiles,
	}

	// Create processor with stream-specific logic
	processor := &config.GenericConfigProcessor{
		Paths: config.Paths{
			AvailableDir: "streams-available",
			EnabledDir:   "streams-enabled",
		},
		StatusMapBuilder: remoteStatusMapBuilder(streams),
		ConfigBuilder:    buildConfig,
		FilterMatcher:    config.DefaultFilterMatcher,
	}

	configs, err := config.GetGenericConfigs(ctx, genericOptions, streams, processor)
	if err != nil {
		return nil, err
	}
	if configs == nil {
		// Encode an empty list as [] instead of null.
		configs = []config.Config{}
	}
	return configs, nil
}

// remoteStatusMapBuilder overrides the filesystem derived status for streams
// owned by a remote namespace, where the deployment intent is stored in the
// database. It does so before the list is filtered and sorted by status.
func remoteStatusMapBuilder(streams []*model.Stream) config.StatusMapBuilder {
	return func(configFiles, enabledConfig []os.DirEntry) map[string]config.Status {
		statusMap := config.DefaultStatusMapBuilder(configFiles, enabledConfig)
		for _, streamModel := range streams {
			if streamModel.Namespace.IsRemoteDeploy() {
				statusMap[filepath.Base(streamModel.Path)] = remoteStatus(streamModel.RemoteEnabled)
			}
		}
		return statusMap
	}
}

// buildConfig creates a config.Config from file information with stream-specific data
func buildConfig(fileName string, fileInfo os.FileInfo, status config.Status, index uint64, namespaceID uint64, namespace *model.Namespace) config.Config {
	indexedStream := GetIndexedStream(fileName)

	// Convert proxy targets, expanding upstream references
	var proxyTargets []config.ProxyTarget
	upstreamService := upstream.GetUpstreamService()

	for _, target := range indexedStream.ProxyTargets {
		// Check if target.Host is an upstream name
		if upstreamDef, exists := upstreamService.GetUpstreamDefinition(target.Host); exists {
			// Replace with upstream servers
			for _, server := range upstreamDef.Servers {
				proxyTargets = append(proxyTargets, config.ProxyTarget{
					Host: server.Host,
					Port: server.Port,
					Type: server.Type,
				})
			}
		} else {
			// Regular proxy target
			proxyTargets = append(proxyTargets, config.ProxyTarget{
				Host: target.Host,
				Port: target.Port,
				Type: target.Type,
			})
		}
	}

	accessMode, accessList := access_list.Summarize(indexedStream.Content)

	return config.Config{
		AccessMode:   accessMode,
		AccessList:   accessList,
		Index:        index,
		Name:         fileName,
		ModifiedAt:   fileInfo.ModTime(),
		Size:         fileInfo.Size(),
		IsDir:        fileInfo.IsDir(),
		Status:       status,
		NamespaceID:  namespaceID,
		Namespace:    namespace,
		ProxyTargets: proxyTargets,
	}
}
