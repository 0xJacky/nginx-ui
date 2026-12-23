package nginx

import (
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
)

type nginxStringCache struct {
	mutex sync.Mutex
	value string
	// failedAt is when getOrRetry last loaded nothing, and failedGeneration
	// the generation it was given then.
	failedAt         time.Time
	failedGeneration uint64
}

func (c *nginxStringCache) get(loader func() string) string {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.value == "" {
		c.value = loader()
	}
	return c.value
}

// getOrRetry is get for a loader that can fail. An empty result is
// remembered for retryAfter, so callers in between get "" at once instead of
// each running the loader again: on a container or SSH target every run is a
// round trip, and validation may ask once per configuration file. It is
// remembered only while generation stays the same, for a loader whose result
// depends on what generation counts.
func (c *nginxStringCache) getOrRetry(retryAfter time.Duration, generation uint64, loader func() string) string {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.value != "" {
		return c.value
	}
	if !c.failedAt.IsZero() && c.failedGeneration == generation && time.Since(c.failedAt) < retryAfter {
		return ""
	}
	c.value = loader()
	if c.value == "" {
		c.failedAt = time.Now()
		c.failedGeneration = generation
	} else {
		c.failedAt = time.Time{}
	}
	return c.value
}

func (c *nginxStringCache) set(value string) {
	c.mutex.Lock()
	c.value = value
	c.failedAt = time.Time{}
	c.mutex.Unlock()
}

var (
	nginxSbinPathCache nginxStringCache
	nginxVOutputCache  nginxStringCache
	nginxTOutputCache  nginxStringCache
)

// resetPathCaches drops everything derived from the target nginx. The values
// describe one control target, so switching targets must not keep serving the
// previous one.
func resetPathCaches() {
	nginxSbinPathCache.set("")
	nginxVOutputCache.set("")
	nginxTOutputCache.set("")
	nginxPrefixCache.set("")
	nginxPIDPathCache.set("")
}

// Returns the path to the nginx executable
func getNginxSbinPath() string {
	// The configured path is read on every call so a settings change takes
	// effect without a restart. Only the discovered path is cached.
	if settings.NginxSettings.SbinPath != "" {
		return settings.NginxSettings.SbinPath
	}

	// The binary runs on another machine in every non-local mode, so a lookup
	// in this container's PATH would name a path the target may not have.
	switch settings.NginxSettings.ControlMode() {
	case settings.ControlModeHostViaSSH:
		return settings.NginxSettings.GetHostSbinPath()
	case settings.ControlModeExternalContainer:
		// docker exec resolves the bare name through the container's PATH,
		// exactly as the `nginx -t` fallback already does.
		return "nginx"
	}

	return nginxSbinPathCache.get(func() string {
		var path string
		var err error
		if targetGOOS() == "windows" {
			path, err = exec.LookPath("nginx.exe")
		} else {
			path, err = exec.LookPath("nginx")
		}
		if err == nil {
			return path
		}
		return ""
	})
}

// nginxVRetryAfter is how long a failed `nginx -V` is remembered before it
// is run again.
const nginxVRetryAfter = 30 * time.Second

func getNginxV() string {
	// No file on the target makes nginx -V fail or succeed.
	return nginxVOutputCache.getOrRetry(nginxVRetryAfter, 0, func() string {
		exePath := getNginxSbinPath()
		out, err := execCommand(exePath, "-V")
		if err != nil {
			logger.Error(err)
			return ""
		}
		return out
	})
}

var nginxVRefreshedAt atomic.Int64

// RefreshVersion forgets the remembered `nginx -V` output, so a version read
// next is the one of the nginx installed now. It does so at most once per
// nginxVRetryAfter, and reports whether it did.
func RefreshVersion() bool {
	now, last := time.Now().UnixNano(), nginxVRefreshedAt.Load()
	if last != 0 && now-last < int64(nginxVRetryAfter) || !nginxVRefreshedAt.CompareAndSwap(last, now) {
		return false
	}
	nginxVOutputCache.set("")
	return true
}

// nginxTRetryAfter is how long a failed `nginx -T` is remembered before it
// is run again.
const nginxTRetryAfter = 30 * time.Second

// getNginxT executes nginx -T and returns the output. The output is kept until
// the control target changes, see ResetHostNginxState, which also forgets a
// failure. A failure is remembered for nginxTRetryAfter, as the default log
// paths are looked up whenever a log is opened, but only until nginx-ui
// changes a file on the target, which may have fixed the configuration.
func getNginxT() string {
	return nginxTOutputCache.getOrRetry(nginxTRetryAfter, TargetGeneration(), func() string {
		exePath := getNginxSbinPath()
		out, err := execCommand(exePath, "-T")
		if err != nil {
			logger.Error(err)
			return ""
		}
		return out
	})
}
