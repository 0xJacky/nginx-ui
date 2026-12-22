package upstream

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
)

// TargetInfo contains proxy target information with source config
type TargetInfo struct {
	ProxyTarget
	ConfigPath string    `json:"config_path"`
	LastSeen   time.Time `json:"last_seen"`
}

// Definition contains upstream block information
type Definition struct {
	Name       string        `json:"name"`
	Servers    []ProxyTarget `json:"servers"`
	ConfigPath string        `json:"config_path"`
	LastSeen   time.Time     `json:"last_seen"`
}

// Service manages upstream availability testing
type Service struct {
	targets         map[string]*TargetInfo // key: host:port
	availabilityMap map[string]*Status     // key: host:port
	configTargets   map[string][]string    // configPath -> []targetKeys
	configUpstreams map[string][]string    // configPath -> []upstreamNames
	// Public upstream definitions storage
	Upstreams                 map[string]*Definition // key: upstream name
	upstreamsMutex            sync.RWMutex
	targetsMutex              sync.RWMutex
	lastUpdateTime            time.Time
	testInProgress            bool
	testMutex                 sync.Mutex
	cachedDisabledSockets     map[string]bool
	disabledSocketsCacheMutex sync.RWMutex
	disabledSocketsCacheValid bool // true if cache is valid, false if needs refresh
	// probeConfigs is part of that cache: the sockets checked with a plugin
	// probe kind.
	probeConfigs map[string]model.UpstreamConfig
	// probeRuns tracks the plugin probes per socket, guarded by targetsMutex.
	probeRuns map[string]*probeRun
}

var (
	upstreamService *Service
	serviceOnce     sync.Once
)

// formatSocketAddress formats a host:port combination into a proper socket address
// For IPv6 addresses, it adds brackets around the host if they're not already present
func formatSocketAddress(host, port string) string {
	// Check if this is an IPv6 address by looking for colons
	if strings.Contains(host, ":") {
		// IPv6 address - check if it already has brackets
		if !strings.HasPrefix(host, "[") {
			return "[" + host + "]:" + port
		}
		// Already has brackets, just append port
		return host + ":" + port
	}
	// IPv4 address or hostname
	return host + ":" + port
}

// GetUpstreamService returns the singleton upstream service instance
func GetUpstreamService() *Service {
	serviceOnce.Do(func() {
		upstreamService = &Service{
			targets:                   make(map[string]*TargetInfo),
			availabilityMap:           make(map[string]*Status),
			configTargets:             make(map[string][]string),
			configUpstreams:           make(map[string][]string),
			Upstreams:                 make(map[string]*Definition),
			lastUpdateTime:            time.Now(),
			disabledSocketsCacheValid: false, // Initialize as invalid to force first load
			probeRuns:                 make(map[string]*probeRun),
		}
	})
	return upstreamService
}

// init registers the ParseProxyTargetsFromRawContent callback
func init() {
	cache.RegisterCallback("upstream.scanForProxyTargets", scanForProxyTargets)
}

// scanForProxyTargets is the callback function for cache scanner
func scanForProxyTargets(configPath string, content []byte) error {
	// Handle file removal - clean up targets from this config
	if len(content) == 0 {
		service := GetUpstreamService()
		service.RemoveConfigTargets(configPath)
		return nil
	}

	// logger.Debug("scanForProxyTargets", configPath)
	// Parse proxy targets and upstream definitions from config content
	result := ParseProxyTargetsAndUpstreamsFromRawContent(string(content))

	service := GetUpstreamService()
	service.updateUpstreamsFromConfig(configPath, result.Upstreams)
	service.updateTargetsFromConfig(configPath, service.filterKnownUpstreamReferences(result.ProxyTargets))
	service.removeKnownUpstreamReferenceTargets()

	return nil
}

// ScanConfig refreshes the proxy targets and upstream definitions of a single
// config file right away instead of waiting for the file watcher. Empty
// content removes everything the file contributed.
func ScanConfig(configPath string, content []byte) error {
	return scanForProxyTargets(configPath, content)
}

// updateTargetsFromConfig updates proxy targets from a specific config file
func (s *Service) updateTargetsFromConfig(configPath string, targets []ProxyTarget) {
	s.targetsMutex.Lock()
	defer s.targetsMutex.Unlock()

	now := time.Now()

	stillReferenced := make(map[string]bool, len(targets))
	for _, target := range targets {
		stillReferenced[formatSocketAddress(target.Host, target.Port)] = true
	}

	// Remove old targets from this config path
	if oldTargetKeys, exists := s.configTargets[configPath]; exists {
		for _, key := range oldTargetKeys {
			if _, exists := s.targets[key]; exists {
				// Only remove if this is the only config using this target
				isOnlyConfig := true
				for otherConfig, otherKeys := range s.configTargets {
					if otherConfig != configPath {
						if slices.Contains(otherKeys, key) {
							isOnlyConfig = false
						}
						if !isOnlyConfig {
							break
						}
					}
				}
				if isOnlyConfig {
					delete(s.targets, key)
					// A target the config still references is added back below.
					// Keep its last result: the periodic rescan and every file
					// event would otherwise report it as unchecked to all
					// clients until the next availability test.
					if !stillReferenced[key] {
						delete(s.availabilityMap, key)
					}
					// logger.Debug("Removed proxy target:", key, "from config:", configPath)
				} else {
					// logger.Debug("Keeping proxy target:", key, "still used by other configs")
				}
			}
		}
	}

	// Add/update new targets
	newTargetKeys := make([]string, 0, len(targets))
	for _, target := range targets {
		key := formatSocketAddress(target.Host, target.Port)
		newTargetKeys = append(newTargetKeys, key)

		if existingTarget, exists := s.targets[key]; exists {
			// Update existing target with latest info
			existingTarget.Scheme = mergeProbeScheme(existingTarget.Scheme, target.Scheme)
			existingTarget.LastSeen = now
			existingTarget.ConfigPath = configPath // Update to latest config that referenced it
			// logger.Debug("Updated proxy target:", key, "from config:", configPath)
		} else {
			// Add new target
			s.targets[key] = &TargetInfo{
				ProxyTarget: target,
				ConfigPath:  configPath,
				LastSeen:    now,
			}
			// logger.Debug("Added proxy target:", key, "type:", target.Type, "from config:", configPath)
		}
	}

	// Update config target mapping
	s.configTargets[configPath] = newTargetKeys
	s.lastUpdateTime = now

	// logger.Debug("Config", configPath, "updated with", len(targets), "targets")
}

// GetTargets returns a copy of current proxy targets
func (s *Service) GetTargets() []ProxyTarget {
	s.targetsMutex.RLock()
	defer s.targetsMutex.RUnlock()

	targets := make([]ProxyTarget, 0, len(s.targets))
	for _, targetInfo := range s.targets {
		targets = append(targets, targetInfo.ProxyTarget)
	}
	return targets
}

// GetTargetInfos returns a copy of current target infos
func (s *Service) GetTargetInfos() []*TargetInfo {
	s.targetsMutex.RLock()
	defer s.targetsMutex.RUnlock()

	targetInfos := make([]*TargetInfo, 0, len(s.targets))
	for _, targetInfo := range s.targets {
		// Create a copy
		targetInfoCopy := &TargetInfo{
			ProxyTarget: targetInfo.ProxyTarget,
			ConfigPath:  targetInfo.ConfigPath,
			LastSeen:    targetInfo.LastSeen,
		}
		targetInfos = append(targetInfos, targetInfoCopy)
	}
	return targetInfos
}

// GetAvailabilityMap returns a copy of current availability results
func (s *Service) GetAvailabilityMap() map[string]*Status {
	s.targetsMutex.RLock()
	defer s.targetsMutex.RUnlock()

	result := make(map[string]*Status)
	for k, v := range s.availabilityMap {
		// Create a copy of the status
		status := *v
		result[k] = &status
	}
	return result
}

// PerformAvailabilityTest performs availability test for all targets
func (s *Service) PerformAvailabilityTest() {
	if !settings.UpstreamCheckSettings.Enabled {
		logger.Debug("Upstream availability check is globally disabled")
		return
	}

	// Prevent concurrent tests
	s.testMutex.Lock()
	if s.testInProgress {
		s.testMutex.Unlock()
		// logger.Debug("Availability test already in progress, skipping")
		return
	}
	s.testInProgress = true
	s.testMutex.Unlock()

	// Ensure we reset the flag when done
	defer func() {
		s.testMutex.Lock()
		s.testInProgress = false
		s.testMutex.Unlock()
	}()

	s.targetsMutex.RLock()
	targetCount := len(s.targets)
	s.targetsMutex.RUnlock()

	if targetCount == 0 {
		logger.Debug("No targets to test")
		return
	}

	// logger.Debug("Performing availability test for", targetCount, "unique targets")

	// Get disabled sockets from cache or database
	disabledSockets := s.getDisabledSockets()
	probeConfigs := s.getProbeConfigs()

	// Separate targets into traditional and consul groups from the start
	s.targetsMutex.RLock()
	regularTargets := make([]ProxyTarget, 0, len(s.targets))
	consulTargets := make([]ProxyTarget, 0, len(s.targets))
	probeTargets := make(map[string]ProxyTarget, len(probeConfigs))

	for _, targetInfo := range s.targets {
		// Check if this socket is disabled
		socketAddr := formatSocketAddress(targetInfo.ProxyTarget.Host, targetInfo.ProxyTarget.Port)
		if disabledSockets[socketAddr] {
			// logger.Debug("Skipping disabled socket:", socketAddr)
			continue
		}

		if _, hasProbe := probeConfigs[socketAddr]; hasProbe && !targetInfo.ProxyTarget.IsConsul {
			probeTargets[socketAddr] = targetInfo.ProxyTarget
		} else if targetInfo.ProxyTarget.IsConsul {
			consulTargets = append(consulTargets, targetInfo.ProxyTarget)
		} else {
			regularTargets = append(regularTargets, targetInfo.ProxyTarget)
		}
	}
	s.targetsMutex.RUnlock()

	// Initialize results map
	results := make(map[string]*Status)

	// Test regular targets using the transport parsed from their pass directives.
	if len(regularTargets) > 0 {
		// logger.Debug("Testing", len(regularTargets), "regular targets")
		regularResults := AvailabilityTestTargets(regularTargets)
		maps.Copy(results, regularResults)
	}

	// Test consul targets using consul-specific logic
	if len(consulTargets) > 0 {
		// logger.Debug("Testing", len(consulTargets), "consul targets")
		consulResults := TestDynamicTargets(consulTargets)
		maps.Copy(results, consulResults)
	}

	// Update availability map
	s.targetsMutex.Lock()
	for socket := range probeTargets {
		// A plugin probe runs on its own schedule. Its last result stays.
		if previous, ok := s.availabilityMap[socket]; ok && previous.ProbeKind == probeConfigs[socket].ProbeKind {
			results[socket] = previous
		}
	}
	s.availabilityMap = results
	s.targetsMutex.Unlock()

	s.startDueProbes(probeTargets, probeConfigs)

	// logger.Debug("Availability test completed for", len(results), "targets")
}

// findUpstreamNameForTarget finds which upstream a target belongs to
func (s *Service) findUpstreamNameForTarget(target ProxyTarget) string {
	s.upstreamsMutex.RLock()
	defer s.upstreamsMutex.RUnlock()

	targetKey := formatSocketAddress(target.Host, target.Port)
	for name, upstream := range s.Upstreams {
		for _, server := range upstream.Servers {
			serverKey := formatSocketAddress(server.Host, server.Port)
			if serverKey == targetKey {
				return name
			}
		}
	}
	return ""
}

// getDisabledSockets queries the database for disabled sockets with event-driven caching
func (s *Service) getDisabledSockets() map[string]bool {
	// Check if cache is valid
	s.disabledSocketsCacheMutex.RLock()
	if s.disabledSocketsCacheValid && s.cachedDisabledSockets != nil {
		// Return a copy of the cached data
		result := make(map[string]bool, len(s.cachedDisabledSockets))
		for k, v := range s.cachedDisabledSockets {
			result[k] = v
		}
		s.disabledSocketsCacheMutex.RUnlock()
		return result
	}
	s.disabledSocketsCacheMutex.RUnlock()

	// Cache invalid or not initialized, refresh from database
	disabled := make(map[string]bool)

	db := model.UseDB()
	if db == nil {
		return disabled
	}

	var configs []model.UpstreamConfig
	if err := db.Where("enabled = ? OR probe_kind <> ?", false, "").Find(&configs).Error; err != nil {
		logger.Error("Failed to query disabled sockets:", err)
		return disabled
	}

	probeConfigs := make(map[string]model.UpstreamConfig)
	for _, config := range configs {
		if !config.Enabled {
			disabled[config.Socket] = true
		} else {
			probeConfigs[config.Socket] = config
		}
	}

	// Update cache and mark as valid
	s.disabledSocketsCacheMutex.Lock()
	s.cachedDisabledSockets = disabled
	s.probeConfigs = probeConfigs
	s.disabledSocketsCacheValid = true
	s.disabledSocketsCacheMutex.Unlock()

	logger.Debug("Disabled sockets cache refreshed from database, found", len(disabled), "disabled sockets")

	// Return a copy to prevent external modification
	result := make(map[string]bool, len(disabled))
	for k, v := range disabled {
		result[k] = v
	}
	return result
}

// InvalidateDisabledSocketsCache invalidates the cache, forcing next read to refresh from database
func (s *Service) InvalidateDisabledSocketsCache() {
	s.disabledSocketsCacheMutex.Lock()
	defer s.disabledSocketsCacheMutex.Unlock()
	s.disabledSocketsCacheValid = false
	logger.Debug("Disabled sockets cache invalidated")
}

// ClearTargets clears all targets (useful for testing or reloading)
func (s *Service) ClearTargets() {
	s.targetsMutex.Lock()
	s.targets = make(map[string]*TargetInfo)
	s.availabilityMap = make(map[string]*Status)
	s.configTargets = make(map[string][]string)
	s.probeRuns = make(map[string]*probeRun)
	s.lastUpdateTime = time.Now()
	s.targetsMutex.Unlock()

	s.upstreamsMutex.Lock()
	s.configUpstreams = make(map[string][]string)
	s.Upstreams = make(map[string]*Definition)
	s.upstreamsMutex.Unlock()

	// logger.Debug("Cleared all proxy targets and upstream definitions")
}

// GetLastUpdateTime returns the last time targets were updated
func (s *Service) GetLastUpdateTime() time.Time {
	s.targetsMutex.RLock()
	defer s.targetsMutex.RUnlock()
	return s.lastUpdateTime
}

// GetTargetCount returns the number of unique targets
func (s *Service) GetTargetCount() int {
	s.targetsMutex.RLock()
	defer s.targetsMutex.RUnlock()
	return len(s.targets)
}

// UpdateUpstreamDefinition updates or adds an upstream definition
func (s *Service) UpdateUpstreamDefinition(name string, servers []ProxyTarget, configPath string) {
	s.upstreamsMutex.Lock()
	defer s.upstreamsMutex.Unlock()

	s.Upstreams[name] = &Definition{
		Name:       name,
		Servers:    servers,
		ConfigPath: configPath,
		LastSeen:   time.Now(),
	}
}

// updateUpstreamsFromConfig replaces the upstream definitions discovered in a specific config file.
func (s *Service) updateUpstreamsFromConfig(configPath string, upstreams map[string][]ProxyTarget) {
	s.upstreamsMutex.Lock()
	defer s.upstreamsMutex.Unlock()

	oldUpstreamNames := s.configUpstreams[configPath]
	currentUpstreamNames := make([]string, 0, len(upstreams))
	currentUpstreamSet := make(map[string]bool, len(upstreams))
	now := time.Now()

	for upstreamName, servers := range upstreams {
		currentUpstreamNames = append(currentUpstreamNames, upstreamName)
		currentUpstreamSet[upstreamName] = true
		s.Upstreams[upstreamName] = &Definition{
			Name:       upstreamName,
			Servers:    append([]ProxyTarget(nil), servers...),
			ConfigPath: configPath,
			LastSeen:   now,
		}
	}

	for _, upstreamName := range oldUpstreamNames {
		if currentUpstreamSet[upstreamName] {
			continue
		}
		if upstream, exists := s.Upstreams[upstreamName]; exists && upstream.ConfigPath == configPath {
			delete(s.Upstreams, upstreamName)
		}
	}

	if len(currentUpstreamNames) == 0 {
		delete(s.configUpstreams, configPath)
		return
	}

	s.configUpstreams[configPath] = currentUpstreamNames
}

// GetUpstreamDefinition returns an upstream definition by name
func (s *Service) GetUpstreamDefinition(name string) (*Definition, bool) {
	s.upstreamsMutex.RLock()
	defer s.upstreamsMutex.RUnlock()

	upstream, exists := s.Upstreams[name]
	if !exists {
		return nil, false
	}

	// Return a copy to avoid race conditions
	return &Definition{
		Name:       upstream.Name,
		Servers:    append([]ProxyTarget(nil), upstream.Servers...),
		ConfigPath: upstream.ConfigPath,
		LastSeen:   upstream.LastSeen,
	}, true
}

// GetAllUpstreamDefinitions returns a copy of all upstream definitions
func (s *Service) GetAllUpstreamDefinitions() map[string]*Definition {
	s.upstreamsMutex.RLock()
	defer s.upstreamsMutex.RUnlock()

	result := make(map[string]*Definition)
	for name, upstream := range s.Upstreams {
		result[name] = &Definition{
			Name:       upstream.Name,
			Servers:    append([]ProxyTarget(nil), upstream.Servers...),
			ConfigPath: upstream.ConfigPath,
			LastSeen:   upstream.LastSeen,
		}
	}
	return result
}

// GetUpstreamConfigPaths returns every config file known to define at least
// one upstream block, sorted and without duplicates.
func (s *Service) GetUpstreamConfigPaths() []string {
	s.upstreamsMutex.RLock()
	defer s.upstreamsMutex.RUnlock()

	seen := make(map[string]bool, len(s.configUpstreams)+len(s.Upstreams))
	for path := range s.configUpstreams {
		seen[path] = true
	}
	for _, upstream := range s.Upstreams {
		if upstream.ConfigPath != "" {
			seen[upstream.ConfigPath] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// IsUpstreamName checks if a given name is a known upstream
func (s *Service) IsUpstreamName(name string) bool {
	s.upstreamsMutex.RLock()
	defer s.upstreamsMutex.RUnlock()
	_, exists := s.Upstreams[name]
	return exists
}

// RemoveConfigTargets removes all targets associated with a specific config file
func (s *Service) RemoveConfigTargets(configPath string) {
	s.removeTargetsForConfig(configPath)
	s.removeUpstreamsForConfig(configPath)
}

func (s *Service) removeTargetsForConfig(configPath string) {
	s.targetsMutex.Lock()
	defer s.targetsMutex.Unlock()

	if targetKeys, exists := s.configTargets[configPath]; exists {
		for _, key := range targetKeys {
			// Check if this target is used by other configs
			isUsedByOthers := false
			for otherConfig, otherKeys := range s.configTargets {
				if otherConfig != configPath {
					if slices.Contains(otherKeys, key) {
						isUsedByOthers = true
					}
					if isUsedByOthers {
						break
					}
				}
			}

			if !isUsedByOthers {
				delete(s.targets, key)
				delete(s.availabilityMap, key)
				// logger.Debug("Removed proxy target:", key, "after config removal:", configPath)
			}
		}
		delete(s.configTargets, configPath)
		s.lastUpdateTime = time.Now()
		// logger.Debug("Removed config targets for:", configPath)
	}
}

func (s *Service) removeUpstreamsForConfig(configPath string) {
	s.upstreamsMutex.Lock()
	defer s.upstreamsMutex.Unlock()

	upstreamNames, exists := s.configUpstreams[configPath]
	if !exists {
		return
	}

	for _, upstreamName := range upstreamNames {
		if upstream, exists := s.Upstreams[upstreamName]; exists && upstream.ConfigPath == configPath {
			delete(s.Upstreams, upstreamName)
		}
	}

	delete(s.configUpstreams, configPath)
}

func (s *Service) filterKnownUpstreamReferences(targets []ProxyTarget) []ProxyTarget {
	filtered := make([]ProxyTarget, 0, len(targets))

	for _, target := range targets {
		if target.Type != "upstream" && s.IsUpstreamName(target.Host) {
			s.applySchemeToUpstream(target.Host, target.Scheme)
			continue
		}
		filtered = append(filtered, target)
	}

	return filtered
}

func (s *Service) removeKnownUpstreamReferenceTargets() {
	s.upstreamsMutex.RLock()
	knownUpstreams := make(map[string]bool, len(s.Upstreams))
	for upstreamName := range s.Upstreams {
		knownUpstreams[upstreamName] = true
	}
	s.upstreamsMutex.RUnlock()

	if len(knownUpstreams) == 0 {
		return
	}

	referenceSchemes := make(map[string]string)
	s.targetsMutex.RLock()
	for _, targetInfo := range s.targets {
		if targetInfo.Type == "upstream" || !knownUpstreams[targetInfo.Host] {
			continue
		}
		referenceSchemes[targetInfo.Host] = mergeProbeScheme(referenceSchemes[targetInfo.Host], targetInfo.Scheme)
	}
	s.targetsMutex.RUnlock()

	for upstreamName, scheme := range referenceSchemes {
		s.applySchemeToUpstream(upstreamName, scheme)
	}

	s.targetsMutex.Lock()
	defer s.targetsMutex.Unlock()

	for key, targetInfo := range s.targets {
		if targetInfo.Type == "upstream" || !knownUpstreams[targetInfo.Host] {
			continue
		}

		delete(s.targets, key)
		delete(s.availabilityMap, key)

		for configPath, targetKeys := range s.configTargets {
			filteredKeys := targetKeys[:0]
			for _, targetKey := range targetKeys {
				if targetKey != key {
					filteredKeys = append(filteredKeys, targetKey)
				}
			}
			if len(filteredKeys) == 0 {
				delete(s.configTargets, configPath)
				continue
			}
			s.configTargets[configPath] = filteredKeys
		}
	}
}

func (s *Service) applySchemeToUpstream(upstreamName, scheme string) {
	if scheme == "" {
		return
	}

	s.upstreamsMutex.Lock()
	definition, exists := s.Upstreams[upstreamName]
	if !exists {
		s.upstreamsMutex.Unlock()
		return
	}

	serverSockets := make([]string, 0, len(definition.Servers))
	for i := range definition.Servers {
		definition.Servers[i].Scheme = mergeProbeScheme(definition.Servers[i].Scheme, scheme)
		serverSockets = append(serverSockets, formatSocketAddress(definition.Servers[i].Host, definition.Servers[i].Port))
	}
	s.upstreamsMutex.Unlock()

	s.targetsMutex.Lock()
	defer s.targetsMutex.Unlock()
	for _, socket := range serverSockets {
		if targetInfo, ok := s.targets[socket]; ok && targetInfo.Type == "upstream" {
			targetInfo.Scheme = mergeProbeScheme(targetInfo.Scheme, scheme)
		}
	}
}
