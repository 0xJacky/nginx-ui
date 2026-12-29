package docker

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/versions"
)

const (
	// containerNameEnv tells the containers of an upgrade which one they replace.
	containerNameEnv = "NGINX_UI_CONTAINER_NAME"

	// shortIDLength is the length of the container ID Docker uses as the default
	// host name, and adds to the network aliases.
	shortIDLength = 12

	// endpointMACVersion is the first API version that takes the MAC address per
	// network instead of per container.
	endpointMACVersion = "1.44"
)

// containerSpec describes a container to create.
type containerSpec struct {
	config     *container.Config
	hostConfig *container.HostConfig
	// networking holds the network the container is created in, nil for the
	// defaults of its network mode.
	networking *network.NetworkingConfig
	// extraNetworks are joined after the creation, because an API before 1.44
	// creates a container in one network only.
	extraNetworks map[string]*network.EndpointSettings
}

// replacementSpec describes a container that runs newImage with everything the
// person configured for old: it starts from the complete configuration of old
// and only takes out what belongs to that one container.
func replacementSpec(old container.InspectResponse, name, newImage, apiVersion string) containerSpec {
	config := *old.Config
	config.Image = newImage
	config.Env = withContainerName(old.Config.Env, name)
	config.OnBuild = nil

	hostConfig := *old.HostConfig
	keepAnonymousVolumes(&hostConfig, old.Mounts)

	// The default host name is the ID of the old container. Docker refuses one
	// for a container that shares the network of another or the name of the host.
	if config.Hostname == shortID(old.ID) || hostConfig.NetworkMode.IsContainer() || hostConfig.UTSMode.IsHost() {
		config.Hostname = ""
		config.Domainname = ""
	}

	spec := containerSpec{config: &config, hostConfig: &hostConfig}
	spec.networking, spec.extraNetworks = replacementNetworks(old, apiVersion)
	return spec
}

// upgradeHelperSpec describes the short-lived container that replaces old. It
// only needs the files of old and access to the Docker daemon.
func upgradeHelperSpec(old container.InspectResponse, name, newImage string, command []string) containerSpec {
	return containerSpec{
		config: &container.Config{
			Image:      newImage,
			Entrypoint: command,
			Env:        withContainerName(old.Config.Env, name),
		},
		hostConfig: &container.HostConfig{
			Binds:       old.HostConfig.Binds,
			Mounts:      old.HostConfig.Mounts,
			VolumesFrom: old.HostConfig.VolumesFrom,
			SecurityOpt: old.HostConfig.SecurityOpt,
		},
	}
}

// withContainerName returns env with containerNameEnv set to name. Earlier
// upgrades left the variable behind.
func withContainerName(env []string, name string) []string {
	result := slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		return strings.HasPrefix(entry, containerNameEnv+"=")
	})
	return append(result, containerNameEnv+"="+name)
}

// keepAnonymousVolumes names the anonymous volumes of the old container in
// hostConfig. Docker would otherwise create empty ones for the new container.
func keepAnonymousVolumes(hostConfig *container.HostConfig, mounted []container.MountPoint) {
	hostConfig.Binds = slices.Clone(hostConfig.Binds)
	hostConfig.Mounts = slices.Clone(hostConfig.Mounts)

	for _, point := range mounted {
		if point.Type != mount.TypeVolume || point.Name == "" {
			continue
		}
		index := slices.IndexFunc(hostConfig.Mounts, func(m mount.Mount) bool {
			return path.Clean(m.Target) == path.Clean(point.Destination)
		})
		if index >= 0 {
			if hostConfig.Mounts[index].Source == "" {
				hostConfig.Mounts[index].Source = point.Name
			}
			continue
		}
		if slices.ContainsFunc(hostConfig.Binds, func(bind string) bool {
			return bindDestination(bind) == path.Clean(point.Destination)
		}) || len(hostConfig.VolumesFrom) > 0 {
			continue
		}
		bind := point.Name + ":" + point.Destination
		if !point.RW {
			bind += ":ro"
		}
		hostConfig.Binds = append(hostConfig.Binds, bind)
	}
}

// bindDestination returns the container path of a "source:destination[:mode]"
// bind.
func bindDestination(bind string) string {
	parts := strings.Split(bind, ":")
	if len(parts) < 2 {
		return ""
	}
	return path.Clean(parts[1])
}

// replacementNetworks returns the network to create the replacement of old in
// and the networks it joins afterwards.
func replacementNetworks(old container.InspectResponse, apiVersion string) (*network.NetworkingConfig, map[string]*network.EndpointSettings) {
	mode := old.HostConfig.NetworkMode
	if mode.IsHost() || mode.IsNone() || mode.IsContainer() || old.NetworkSettings == nil {
		return nil, nil
	}

	var primary *network.EndpointSettings
	extra := map[string]*network.EndpointSettings{}
	for name, endpoint := range old.NetworkSettings.Networks {
		if endpoint == nil {
			continue
		}
		isPrimary := name == mode.NetworkName() || endpoint.NetworkID != "" && endpoint.NetworkID == string(mode)
		settings := replacementEndpoint(endpoint, old.ID)
		if isPrimary {
			primary = settings
			continue
		}
		extra[name] = settings
	}

	// Docker reports the address only when the person chose it.
	mac := old.Config.MacAddress //nolint:staticcheck // the only place that tells a chosen address from a generated one
	hasMAC := mac != "" && versions.GreaterThanOrEqualTo(apiVersion, endpointMACVersion)

	// The default bridge takes no aliases or fixed addresses, so the endpoint is
	// only sent there when it has something to say.
	if primary == nil || !mode.IsUserDefined() {
		primary = &network.EndpointSettings{}
		if !hasMAC {
			return nil, extra
		}
	}
	if hasMAC {
		primary.MacAddress = mac
	}
	return &network.NetworkingConfig{
		EndpointsConfig: map[string]*network.EndpointSettings{string(mode): primary},
	}, extra
}

// replacementEndpoint copies the configured part of an endpoint. The rest is
// the state of the old container, such as the address it was given.
func replacementEndpoint(endpoint *network.EndpointSettings, oldID string) *network.EndpointSettings {
	aliases := slices.DeleteFunc(slices.Clone(endpoint.Aliases), func(alias string) bool {
		return alias == shortID(oldID)
	})
	return &network.EndpointSettings{
		IPAMConfig: endpoint.IPAMConfig,
		Links:      slices.Clone(endpoint.Links),
		Aliases:    aliases,
		DriverOpts: maps.Clone(endpoint.DriverOpts),
		GwPriority: endpoint.GwPriority,
	}
}

func shortID(id string) string {
	return id[:min(len(id), shortIDLength)]
}
