package platform

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func detectOS(i *Info) {
	v := windows.RtlGetVersion()
	name := "Windows 10"
	if v.MajorVersion == 10 && v.BuildNumber >= 22000 {
		name = "Windows 11"
	} else if v.MajorVersion != 10 {
		name = fmt.Sprintf("Windows %d.%d", v.MajorVersion, v.MinorVersion)
	}
	i.Version = fmt.Sprintf("%s (build %d)", name, v.BuildNumber)
	i.IsElevated = windows.GetCurrentProcessToken().IsElevated()
	i.CanElevate = true // UAC
	for _, b := range []string{"winget", "scoop", "choco"} {
		if i.Has(b) {
			i.PkgMgrs = append(i.PkgMgrs, b)
		}
	}
}

func sudoUserHome(string) string { return "" }
