package stream

import (
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/inspect/inherit"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
)

// Duplicate duplicates a site by copying the file
func Duplicate(src, dst string) (err error) {
	src, err = ResolveAvailablePath(src)
	if err != nil {
		return err
	}

	dst, err = ResolveAvailablePath(dst)
	if err != nil {
		return err
	}

	// A running save may still take back what it wrote, so the source and
	// nginx.conf are only read, and the name only taken, between saves.
	release := config.LockApply()
	defer release()

	destinationExists, err := nginx.Exists(dst)
	if err != nil {
		return err
	}
	if destinationExists {
		return ErrDstFileExists
	}

	content, err := nginx.ReadFile(src)
	if err != nil {
		return err
	}

	err = inherit.ValidateCopy(dst, src, "stream", string(content))
	if err != nil {
		return err
	}

	err = nginx.WriteFile(dst, content, 0644)
	if err != nil {
		return
	}

	return
}
