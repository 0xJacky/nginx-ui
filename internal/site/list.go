package site

import (
	"context"
	"os"
	"path/filepath"

	"github.com/0xJacky/Nginx-UI/internal/access_list"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"gorm.io/gorm/clause"
)

// ListOptions represents the options for listing sites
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

// GetSiteConfigs retrieves and processes site configurations with database integration
func GetSiteConfigs(ctx context.Context, options *ListOptions, sites []*model.Site) ([]config.Config, error) {
	// Convert to generic options
	genericOptions := &config.GenericListOptions{
		Search:      options.Search,
		Name:        options.Name,
		Status:      options.Status,
		OrderBy:     options.OrderBy,
		Sort:        options.Sort,
		NamespaceID: options.NamespaceID,
		IncludeDirs: false, // Filter out directories for site configurations

		WithholdSecretFiles: options.WithholdSecretFiles,
		WithholdDataFiles:   options.WithholdDataFiles,
	}

	// Create processor with site-specific logic
	processor := &config.GenericConfigProcessor{
		Paths: config.Paths{
			AvailableDir: "sites-available",
			EnabledDir:   "sites-enabled",
		},
		StatusMapBuilder: remoteStatusMapBuilder(sites),
		ConfigBuilder:    newConfigBuilder(),
		FilterMatcher:    config.DefaultFilterMatcher,
	}

	configs, err := config.GetGenericConfigs(ctx, genericOptions, sites, processor)
	if err != nil {
		return nil, err
	}

	if configs == nil {
		// Encode an empty list as [] instead of null.
		configs = []config.Config{}
	}
	return attachSiteMetadata(configs, sites)
}

// applySiteDescriptions maps DB site descriptions to config entries by basename.
func applySiteDescriptions(configs []config.Config, sites []*model.Site) []config.Config {
	sitesByName := make(map[string]*model.Site, len(sites))
	for _, siteModel := range sites {
		sitesByName[filepath.Base(siteModel.Path)] = siteModel
	}

	for i := range configs {
		if siteModel, ok := sitesByName[configs[i].Name]; ok {
			configs[i].Description = siteModel.Description
		}
	}

	return configs
}

func attachSiteMetadata(configs []config.Config, sites []*model.Site) ([]config.Config, error) {
	sitesByName := make(map[string]*model.Site, len(sites))
	for _, siteModel := range sites {
		sitesByName[filepath.Base(siteModel.Path)] = siteModel
	}

	missingPathsSet := make(map[string]struct{})
	for _, cfg := range configs {
		if _, ok := sitesByName[cfg.Name]; ok {
			continue
		}
		path, err := ResolveAvailablePath(cfg.Name)
		if err != nil {
			continue
		}
		missingPathsSet[path] = struct{}{}
	}

	if len(missingPathsSet) > 0 {
		missingPaths := make([]string, 0, len(missingPathsSet))
		records := make([]*model.Site, 0, len(missingPathsSet))
		for path := range missingPathsSet {
			missingPaths = append(missingPaths, path)
			records = append(records, &model.Site{Path: path})
		}

		s := query.Site
		if err := s.Clauses(clause.OnConflict{DoNothing: true}).Create(records...); err != nil {
			return nil, err
		}

		var created []*model.Site
		if err := model.UseDB().Where("path IN ?", missingPaths).Find(&created).Error; err != nil {
			return nil, err
		}

		for _, siteModel := range created {
			sitesByName[filepath.Base(siteModel.Path)] = siteModel
		}
	}

	for i := range configs {
		siteModel := sitesByName[configs[i].Name]
		if siteModel == nil {
			continue
		}
		configs[i].Index = siteModel.ID
		configs[i].Description = siteModel.Description
		configs[i].ManagedBy = siteModel.ManagedBy
	}

	return configs, nil
}

// remoteStatusMapBuilder overrides the filesystem derived status for sites
// owned by a remote namespace, where the deployment intent is stored in the
// database. It does so before the list is filtered and sorted by status.
func remoteStatusMapBuilder(sites []*model.Site) config.StatusMapBuilder {
	return func(configFiles, enabledConfig []os.DirEntry) map[string]config.Status {
		statusMap := config.SiteStatusMapBuilder(MaintenanceSuffix)(configFiles, enabledConfig)
		for _, siteModel := range sites {
			if siteModel.Namespace.IsRemoteDeploy() {
				statusMap[filepath.Base(siteModel.Path)] = config.Status(remoteStatus(siteModel.RemoteEnabled))
			}
		}
		return statusMap
	}
}

// newConfigBuilder returns the builder of one list call. The nginx default
// log paths are resolved once for the whole list instead of once per site.
func newConfigBuilder() config.Builder {
	defaults := &defaultLogResolver{}
	return func(fileName string, fileInfo os.FileInfo, status config.Status, index uint64, namespaceID uint64, namespace *model.Namespace) config.Config {
		return buildSiteConfig(defaults, fileName, fileInfo, status, index, namespaceID, namespace)
	}
}

// buildConfig creates a config.Config from file information with site-specific data
func buildConfig(fileName string, fileInfo os.FileInfo, status config.Status, index uint64, namespaceID uint64, namespace *model.Namespace) config.Config {
	return buildSiteConfig(&defaultLogResolver{}, fileName, fileInfo, status, index, namespaceID, namespace)
}

func buildSiteConfig(defaults *defaultLogResolver, fileName string, fileInfo os.FileInfo, status config.Status, index uint64, namespaceID uint64, namespace *model.Namespace) config.Config {
	indexedSite := GetIndexedSite(fileName)

	// Convert proxy targets, expanding upstream references
	var proxyTargets []config.ProxyTarget
	upstreamService := upstream.GetUpstreamService()

	for _, target := range indexedSite.ProxyTargets {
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

	accessMode, accessList := access_list.Summarize(indexedSite.Content)

	// The default log only matters for a kind the site declares no directive for
	var defaultAccessLog, defaultErrorLog string
	if !hasLogDirective(indexedSite.LogDirectives, "access") || !hasLogDirective(indexedSite.LogDirectives, "error") {
		defaultAccessLog, defaultErrorLog = defaults.get()
	}
	logPaths := resolveLogPaths(indexedSite.LogDirectives, defaultAccessLog, defaultErrorLog, utils.IsValidLogPath)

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
		Urls:         indexedSite.Urls,
		ProxyTargets: proxyTargets,

		AccessLogPath:      logPaths.AccessPath,
		AccessLogInherited: logPaths.AccessInherited,
		ErrorLogPath:       logPaths.ErrorPath,
		ErrorLogInherited:  logPaths.ErrorInherited,
	}
}
