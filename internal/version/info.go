package version

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/0xJacky/Nginx-UI/internal/helper"
)

type RuntimeInfo struct {
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	ExPath     string `json:"ex_path"`
	CurVersion *Info  `json:"cur_version"`
	InDocker   bool   `json:"in_docker"`
}

func GetRuntimeInfo() (r RuntimeInfo, err error) {
	ex, err := os.Executable()
	if err != nil {
		err = fmt.Errorf("service.GetRuntimeInfo os.Executable() err: %w", err)
		return
	}
	realPath, err := filepath.EvalSymlinks(ex)
	if err != nil {
		err = fmt.Errorf("service.GetRuntimeInfo filepath.EvalSymlinks() err: %w", err)
		return
	}

	r = RuntimeInfo{
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		ExPath:     realPath,
		CurVersion: GetVersionInfo(),
		InDocker:   helper.InNginxUIOfficialDocker(),
	}

	return
}
