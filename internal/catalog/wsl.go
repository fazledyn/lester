package catalog

// WSLHint is printed after a clean inside WSL: freeing space in the distro
// does not shrink the Windows-side virtual disk.
const WSLHint = `WSL note: space freed inside WSL is not returned to Windows automatically.
From Windows (PowerShell), run:
  wsl --shutdown
  wsl --manage %s --set-sparse true    # newer WSL: the disk then shrinks on its own
or compact the disk once with Optimize-VHD (Hyper-V) or diskpart "compact vdisk".`

func wslTargets() []*Target {
	return []*Target{
		{
			ID: "wsl.fstrim", Category: WSL, Name: "Trim the WSL file system", Risk: Advanced, WSLOnly: true, Root: true,
			Help:     "fstrim -av: tells the virtual disk which blocks are free, so a sparse VHD can give them back to Windows.",
			Requires: []string{"fstrim"},
			Cmd:      [][]string{{"fstrim", "-av"}}, CmdOnly: true,
		},
	}
}
