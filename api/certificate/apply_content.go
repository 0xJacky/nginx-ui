package certificate

import (
	"errors"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/uozi-tech/cosy/logger"
)

// applyCertificateContent writes an edited certificate and makes Nginx load it.
// Without the reload Nginx keeps serving the previous certificate from memory.
// Content the files already hold is neither written nor loaded again, so saving
// other fields of a certificate leaves Nginx alone.
func applyCertificateContent(content *cert.Content) error {
	if content.SSLCertificate == "" && content.SSLCertificateKey == "" {
		return nil
	}

	// Serialize with configuration saves, whose nginx test covers these files.
	release := config.LockApply()
	defer release()

	if content.MatchesFiles() {
		return nil
	}

	paths := []string{content.SSLCertificatePath, content.SSLCertificateKeyPath}
	snapshots := make([]config.FileSnapshot, len(paths))
	for i, path := range paths {
		snapshot, err := config.CaptureFile(path)
		if err != nil {
			return err
		}
		snapshots[i] = snapshot
	}
	rollback := func() error {
		var failures []error
		for i, path := range paths {
			if err := snapshots[i].Restore(path); err != nil {
				failures = append(failures, err)
			}
		}
		return errors.Join(failures...)
	}

	wasHealthy := !nginx.Control(nginx.TestConfig).IsError()
	if err := content.WriteFile(); err != nil {
		return config.RollbackError(err, rollback)
	}

	result := nginx.Control(nginx.TestConfig)
	if !result.IsError() {
		result = nginx.Control(nginx.Reload)
	}
	if !result.IsError() {
		return nil
	}
	// A configuration that was broken before may be waiting for exactly this
	// certificate, so the valid pair stays and the next reload picks it up.
	if !wasHealthy {
		logger.Warnf("Stored the certificate %s, but Nginx could not load it yet: %v",
			content.SSLCertificatePath, result.GetError())
		return nil
	}
	return config.RollbackError(result.GetError(), rollback)
}
