package docker

import (
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	oldID    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	newImage = "uozi/nginx-ui:v9.9.9"
)

func inspected(mode container.NetworkMode) container.InspectResponse {
	return container.InspectResponse{
		ContainerJSONBase: &container.ContainerJSONBase{
			ID:         oldID,
			HostConfig: &container.HostConfig{NetworkMode: mode},
		},
		Config:          &container.Config{Image: "uozi/nginx-ui:v1.0.0", Hostname: oldID[:12]},
		NetworkSettings: &container.NetworkSettings{},
	}
}

func TestReplacementKeepsTheContainerOptions(t *testing.T) {
	stopTimeout, pids, useInit := 42, int64(200), true
	old := inspected("bridge")
	old.Config.User = "1000"
	old.Config.StopTimeout = &stopTimeout
	old.Config.Labels = map[string]string{"team": "web"}
	old.Config.Healthcheck = &container.HealthConfig{Test: []string{"CMD", "true"}}
	old.Config.Env = []string{"TZ=UTC", "NGINX_UI_CONTAINER_NAME=earlier"}
	*old.HostConfig = container.HostConfig{
		NetworkMode: "bridge",
		ExtraHosts:  []string{"host.docker.internal:host-gateway"},
		CapAdd:      []string{"CAP_NET_ADMIN"},
		CapDrop:     []string{"CAP_MKNOD"},
		DNS:         []string{"192.0.2.53"},
		SecurityOpt: []string{"no-new-privileges"},
		Sysctls:     map[string]string{"net.core.somaxconn": "1024"},
		ShmSize:     128 << 20,
		Init:        &useInit,
		Resources:   container.Resources{Memory: 512 << 20, MemorySwap: 1 << 30, NanoCPUs: 1_500_000_000, PidsLimit: &pids},
	}
	want := *old.HostConfig

	spec := replacementSpec(old, "nginx-ui", newImage, "1.47")
	assert.Equal(t, want, *spec.hostConfig)
	assert.Equal(t, newImage, spec.config.Image)
	assert.Equal(t, "1000", spec.config.User)
	assert.Equal(t, &stopTimeout, spec.config.StopTimeout)
	assert.Equal(t, old.Config.Labels, spec.config.Labels)
	assert.Equal(t, old.Config.Healthcheck, spec.config.Healthcheck)
	assert.Equal(t, []string{"TZ=UTC", "NGINX_UI_CONTAINER_NAME=nginx-ui"}, spec.config.Env)

	assert.Equal(t, "uozi/nginx-ui:v1.0.0", old.Config.Image, "the inspected container must not change")
}

func TestReplacementHostname(t *testing.T) {
	for name, tt := range map[string]struct {
		mode     container.NetworkMode
		uts      container.UTSMode
		hostname string
		want     string
	}{
		"generated":                {mode: "bridge", hostname: oldID[:12]},
		"chosen":                   {mode: "bridge", hostname: "edge-1", want: "edge-1"},
		"network of the host":      {mode: "host", hostname: "server", want: "server"},
		"network of a container":   {mode: "container:other", hostname: "other"},
		"name space of the server": {mode: "bridge", uts: "host", hostname: "server"},
	} {
		t.Run(name, func(t *testing.T) {
			old := inspected(tt.mode)
			old.Config.Hostname, old.HostConfig.UTSMode = tt.hostname, tt.uts
			assert.Equal(t, tt.want, replacementSpec(old, "nginx-ui", newImage, "1.47").config.Hostname)
		})
	}
}

func TestReplacementNetworks(t *testing.T) {
	old := inspected("app_default")
	old.NetworkSettings.Networks = map[string]*network.EndpointSettings{
		"app_default": {
			Aliases:    []string{"nginx-ui", oldID[:12]},
			IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: "172.30.0.10"},
			NetworkID:  "net-1", EndpointID: "endpoint", IPAddress: "172.30.0.10", MacAddress: "02:42:ac:1e:00:0a",
		},
		"monitoring": {Aliases: []string{"edge"}, IPAddress: "172.31.0.2"},
	}

	spec := replacementSpec(old, "nginx-ui", newImage, "1.47")
	require.NotNil(t, spec.networking)
	assert.Equal(t, map[string]*network.EndpointSettings{"app_default": {
		Aliases:    []string{"nginx-ui"},
		IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: "172.30.0.10"},
	}}, spec.networking.EndpointsConfig)
	assert.Equal(t, map[string]*network.EndpointSettings{"monitoring": {Aliases: []string{"edge"}}}, spec.extraNetworks)

	t.Run("by network ID", func(t *testing.T) {
		old.HostConfig.NetworkMode = "net-1"
		spec := replacementSpec(old, "nginx-ui", newImage, "1.47")
		assert.Contains(t, spec.networking.EndpointsConfig, "net-1")
		assert.Len(t, spec.extraNetworks, 1)
	})

	t.Run("default bridge", func(t *testing.T) {
		old := inspected("bridge")
		old.NetworkSettings.Networks = map[string]*network.EndpointSettings{"bridge": {IPAddress: "172.17.0.2"}}
		spec := replacementSpec(old, "nginx-ui", newImage, "1.47")
		assert.Nil(t, spec.networking)
		assert.Empty(t, spec.extraNetworks)
	})

	t.Run("host", func(t *testing.T) {
		old := inspected("host")
		old.NetworkSettings.Networks = map[string]*network.EndpointSettings{"host": {}}
		spec := replacementSpec(old, "nginx-ui", newImage, "1.47")
		assert.Nil(t, spec.networking)
		assert.Empty(t, spec.extraNetworks)
	})

	t.Run("chosen MAC address", func(t *testing.T) {
		const mac = "02:42:ac:11:00:99"
		old := inspected("bridge")
		old.Config.MacAddress = mac //nolint:staticcheck // still how Docker reports it
		spec := replacementSpec(old, "nginx-ui", newImage, "1.47")
		require.NotNil(t, spec.networking)
		assert.Equal(t, mac, spec.networking.EndpointsConfig["bridge"].MacAddress)
		// An older API takes it from the container configuration only.
		assert.Nil(t, replacementSpec(old, "nginx-ui", newImage, "1.43").networking)
	})
}

func TestReplacementKeepsAnonymousVolumes(t *testing.T) {
	old := inspected("bridge")
	old.HostConfig.Binds = []string{"/srv/nginx:/etc/nginx", "named:/www:ro"}
	old.HostConfig.Mounts = []mount.Mount{{Type: mount.TypeVolume, Target: "/cache"}}
	old.Mounts = []container.MountPoint{
		{Type: mount.TypeBind, Source: "/srv/nginx", Destination: "/etc/nginx", RW: true},
		{Type: mount.TypeVolume, Name: "named", Destination: "/www"},
		{Type: mount.TypeVolume, Name: "anon-cache", Destination: "/cache", RW: true},
		{Type: mount.TypeVolume, Name: "anon-data", Destination: "/etc/nginx-ui", RW: true},
	}

	spec := replacementSpec(old, "nginx-ui", newImage, "1.47")
	assert.Equal(t, []string{"/srv/nginx:/etc/nginx", "named:/www:ro", "anon-data:/etc/nginx-ui"}, spec.hostConfig.Binds)
	assert.Equal(t, "anon-cache", spec.hostConfig.Mounts[0].Source)
	assert.Empty(t, old.HostConfig.Mounts[0].Source, "the inspected container must not change")
}

// Compose files with the long volume syntax put the Docker socket in Mounts.
func TestUpgradeHelperReachesTheDockerSocket(t *testing.T) {
	old := inspected("bridge")
	old.HostConfig.Mounts = []mount.Mount{{Type: mount.TypeBind, Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"}}
	old.HostConfig.PublishAllPorts = true

	spec := upgradeHelperSpec(old, "nginx-ui", newImage, []string{"nginx-ui", "upgrade-docker-step2"})
	assert.Equal(t, old.HostConfig.Mounts, spec.hostConfig.Mounts)
	assert.False(t, spec.hostConfig.PublishAllPorts, "the old container still holds its ports")
	assert.Contains(t, spec.config.Env, "NGINX_UI_CONTAINER_NAME=nginx-ui")
}
