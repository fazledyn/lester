package platform

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func detectOS(i *Info) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output(); err == nil {
		i.Version = strings.TrimSpace(string(out))
	}
	i.IsElevated = isElevated()
	i.CanElevate = i.Has("sudo")
	for _, b := range []string{"brew", "port", "nix"} {
		if i.Has(b) {
			i.PkgMgrs = append(i.PkgMgrs, b)
		}
	}
}
