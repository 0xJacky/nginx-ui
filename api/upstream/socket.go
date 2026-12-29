package upstream

import (
	"net/http"
	"sort"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// SocketInfo represents a socket with its configuration and health status
type SocketInfo struct {
	Socket       string           `json:"socket"`        // host:port
	Host         string           `json:"host"`          // hostname/IP
	Port         string           `json:"port"`          // port number
	Type         string           `json:"type"`          // proxy_pass, grpc_pass, or upstream
	IsConsul     bool             `json:"is_consul"`     // whether this is a consul service
	UpstreamName string           `json:"upstream_name"` // which upstream this belongs to (if any)
	LastCheck    string           `json:"last_check"`    // last time health check was performed
	Status       *upstream.Status `json:"status"`        // health check status
	Enabled      bool             `json:"enabled"`       // whether health check is enabled
	ProbeKind    string           `json:"probe_kind"`    // plugin probe kind the check uses, empty for the built-in connect
}

// GetSocketList returns all sockets with their configuration and health status
func GetSocketList(c *gin.Context) {
	service := upstream.GetUpstreamService()

	// Get all target infos
	targets := service.GetTargetInfos()

	// Get availability map
	availabilityMap := service.GetAvailabilityMap()

	// Get all socket configurations from database
	u := query.UpstreamConfig
	configs, err := u.Find()
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Create a map for quick lookup of enabled status
	configMap := make(map[string]*model.UpstreamConfig, len(configs))
	for _, config := range configs {
		configMap[config.Socket] = config
	}

	upstreamNames := upstreamNamesBySocket(service.GetAllUpstreamDefinitions())

	// Build response
	result := make([]SocketInfo, 0, len(targets))
	for _, target := range targets {
		socketAddr := formatSocketAddress(target.Host, target.Port)

		// Get enabled status from database, default to true if not found
		enabled := true
		probeKind := ""
		if config, exists := configMap[socketAddr]; exists {
			enabled = config.Enabled
			probeKind = config.ProbeKind
		}

		// Get health status
		var status *upstream.Status
		if s, exists := availabilityMap[socketAddr]; exists {
			status = s
		}

		info := SocketInfo{
			Socket:       socketAddr,
			Host:         target.Host,
			Port:         target.Port,
			Type:         target.Type,
			IsConsul:     target.IsConsul,
			UpstreamName: upstreamNames[socketAddr],
			LastCheck:    target.LastSeen.Format("2006-01-02 15:04:05"),
			Status:       status,
			Enabled:      enabled,
			ProbeKind:    probeKind,
		}
		result = append(result, info)
	}

	// Sort by socket address for stable ordering
	sort.Slice(result, func(i, j int) bool {
		return result[i].Socket < result[j].Socket
	})

	c.JSON(http.StatusOK, internalmcp.StatusTextsFor(internalmcp.IsReadOnlyServiceTokenRequest(c), gin.H{
		"data":                        result,
		"global_health_check_enabled": settings.UpstreamCheckSettings.Enabled,
	}))
}

func GetHealthCheckStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"enabled":          settings.UpstreamCheckSettings.Enabled,
		"interval_seconds": settings.UpstreamCheckSettings.IntervalSeconds,
	})
}

// GetSocketConfig returns how a socket is checked. A service token gets the
// form values of a plugin probe kind redacted: the plugin defines that form, so
// any of its values may be a credential.
func GetSocketConfig(c *gin.Context) {
	config, err := loadSocketConfig(c.Param("socket"))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if internalmcp.IsServiceTokenRequest(c) {
		config.ProbeConfig = internalmcp.RedactValues(config.ProbeConfig)
	}
	c.JSON(http.StatusOK, config)
}

// loadSocketConfig returns the stored configuration of a socket, or the default
// of one that has none yet.
func loadSocketConfig(socket string) (*model.UpstreamConfig, error) {
	u := query.UpstreamConfig
	configs, err := u.Where(u.Socket.Eq(socket)).Limit(1).Find()
	if err != nil {
		return nil, err
	}
	if len(configs) == 0 {
		return &model.UpstreamConfig{Socket: socket, Enabled: true}, nil
	}
	return configs[0], nil
}

// UpdateSocketConfigRequest represents the request body for updating socket config
type UpdateSocketConfigRequest struct {
	Enabled bool `json:"enabled"`
	// Probe changes how the socket is checked. Left out, the check stays as it is.
	Probe *upstream.ProbeSettings `json:"probe"`
}

// UpdateSocketConfig updates the enabled status and the check of a socket
func UpdateSocketConfig(c *gin.Context) {
	var req UpdateSocketConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	config, err := loadSocketConfig(c.Param("socket"))
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	config.Enabled = req.Enabled
	if req.Probe != nil {
		if err = req.Probe.Apply(config); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}
	if err = query.UpstreamConfig.Save(config); err != nil {
		logger.Error("Failed to save socket config:", err)
		cosy.ErrHandler(c, err)
		return
	}

	// Let the change take effect immediately
	service := upstream.GetUpstreamService()
	if req.Probe != nil {
		service.ProbeConfigChanged(config.Socket)
	} else {
		service.InvalidateDisabledSocketsCache()
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Socket config updated successfully",
	})
}

// upstreamNamesBySocket maps every server address to the upstream it belongs
// to. One that several upstreams share gets the first name in alphabetical
// order.
func upstreamNamesBySocket(definitions map[string]*upstream.Definition) map[string]string {
	names := make(map[string]string, len(definitions))
	for name, definition := range definitions {
		for _, server := range definition.Servers {
			address := formatSocketAddress(server.Host, server.Port)
			if known, found := names[address]; !found || name < known {
				names[address] = name
			}
		}
	}
	return names
}
