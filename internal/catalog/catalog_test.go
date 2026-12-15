package catalog

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/fazledyn/lester/internal/platform"
)

func TestCatalogIntegrity(t *testing.T) {
	ids := map[string]bool{}
	cats := map[Category]bool{}
	for _, c := range Categories {
		cats[c.ID] = true
	}
	for _, tg := range All() {
		if tg.ID == "" || tg.Name == "" || ids[tg.ID] {
			t.Errorf("bad or duplicate id %q", tg.ID)
		}
		ids[tg.ID] = true
		if !cats[tg.Category] {
			t.Errorf("%s: unknown category %q", tg.ID, tg.Category)
		}
		if tg.Paths == nil && tg.Cmd == nil && tg.Run == nil {
			t.Errorf("%s: nothing to do", tg.ID)
		}
		if tg.CmdOnly && len(tg.Cmd) == 0 {
			t.Errorf("%s: CmdOnly without Cmd", tg.ID)
		}
		for goos, pats := range tg.Paths {
			for _, p := range pats {
				if !doublestar.ValidatePattern(p) {
					t.Errorf("%s/%s: invalid pattern %q", tg.ID, goos, p)
				}
				// Every pattern must be anchored somewhere specific.
				if !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, "$") && !strings.HasPrefix(p, "%") && !strings.HasPrefix(p, "/") {
					t.Errorf("%s: pattern %q is not anchored", tg.ID, p)
				}
				if p == "~/*" || p == "/*" || strings.HasSuffix(p, "**") {
					t.Errorf("%s: pattern %q is far too broad", tg.ID, p)
				}
			}
		}
	}
}

func TestForEachOS(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		info := platform.Fake(goos, filepath.FromSlash("/home/u"), nil, "docker", "apt-get", "journalctl", "snap")
		info.DistroLike = "debian"
		got := For(info, []string{"dev.npm"})
		if len(got) < 10 {
			t.Errorf("%s: only %d targets", goos, len(got))
		}
		for _, tg := range got {
			if tg.ID == "dev.npm" {
				t.Errorf("%s: disabled target returned", goos)
			}
			if len(tg.OS) > 0 && tg.OS[0] != goos {
				t.Errorf("%s: got foreign target %s", goos, tg.ID)
			}
			if tg.WSLOnly {
				t.Errorf("%s: WSL target without WSL", goos)
			}
		}
	}
	wsl := platform.Fake("linux", "/home/u", nil, "fstrim")
	wsl.IsWSL = true
	found := false
	for _, tg := range For(wsl, nil) {
		found = found || tg.ID == "wsl.fstrim"
	}
	if !found {
		t.Error("wsl.fstrim missing under WSL")
	}
}

func TestParseSize(t *testing.T) {
	cases := []struct {
		in   string
		base float64
		want int64
	}{
		{"1.5GB", 1000, 1_500_000_000},
		{"512MB", 1000, 512_000_000},
		{"3.4kB", 1000, 3400},
		{"0B", 1000, 0},
		{"1.0G", 1024, 1 << 30},
		{"56.0M", 1024, 56 << 20},
		{"8K", 1024, 8192},
		{"2GiB", 1024, 2 << 30},
	}
	for _, c := range cases {
		got, err := ParseSize(c.in, c.base)
		if err != nil || got != c.want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", c.in, got, err, c.want)
		}
	}
	if _, err := ParseSize("lots", 1000); err == nil {
		t.Error("want error")
	}
}

func TestParsers(t *testing.T) {
	snap := `Name    Version   Rev    Tracking       Publisher   Notes
core20  20240111  2182   latest/stable  canonical✓  base,disabled
core20  20240416  2264   latest/stable  canonical✓  base
firefox 126.0     4336   latest/stable  mozilla✓    disabled
`
	got := parseSnapDisabled(snap)
	if len(got) != 2 || got[0] != [2]string{"core20", "2182"} || got[1] != [2]string{"firefox", "4336"} {
		t.Errorf("snap: %v", got)
	}
	out := "Deleted build cache objects:\nabc\n\nTotal reclaimed space: 1.2GB\n"
	if n := parseReclaimed(out + "Total reclaimed space: 300MB\n"); n != 1_500_000_000 {
		t.Errorf("reclaimed %d", n)
	}
}

func TestSystemdTargets(t *testing.T) {
	info := platform.Fake("linux", "/home/u", nil, "journalctl")
	has := func() bool {
		for _, tg := range For(info, nil) {
			if tg.ID == "linux.journal" {
				return true
			}
		}
		return false
	}
	if has() {
		t.Error("journal offered without systemd")
	}
	info.Systemd = true
	if !has() {
		t.Error("journal missing with systemd")
	}
}

func TestJetBrainsKeepsLocalHistory(t *testing.T) {
	tg := ByID("dev.jetbrains")
	for goos, pats := range tg.Paths {
		for _, p := range pats {
			if strings.HasSuffix(p, "JetBrains/*") || strings.HasSuffix(p, "JetBrains/*/*") && !strings.Contains(p, "Logs") {
				t.Errorf("%s: %s would take the whole product folder, including LocalHistory", goos, p)
			}
		}
	}
}

func TestDockerEstimates(t *testing.T) {
	e := &Env{Exec: func(_ Ctx, argv ...string) (string, error) {
		switch strings.Join(argv[:3], " ") {
		case "docker system df":
			return "Images\t5GB (80%)\nContainers\t0B (0%)\nLocal Volumes\t2GB (100%)\nBuild Cache\t1GB\n", nil
		case "docker images --filter":
			return "300MB\n200MB\n", nil
		}
		return "", nil
	}}
	d, _ := dockerDanglingSize(context.Background(), e)
	all, _ := dockerImagesSize(context.Background(), e)
	if d != 1_500_000_000 || all != 5_000_000_000 {
		t.Fatalf("dangling=%d all=%d", d, all)
	}
	if n := parseReclaimed("ID\tRECLAIMABLE\tSIZE\nabc\ttrue\t1GB\nTotal:\t1.2GB\n"); n != 1_200_000_000 {
		t.Fatalf("buildx total: %d", n)
	}
}

func TestDockerStopped(t *testing.T) {
	const a = "aaaaaaaaaaaa1111111111111111111111111111111111111111111111111111"
	const b = "bbbbbbbbbbbb2222222222222222222222222222222222222222222222222222"
	var cmds []string
	removed := false
	e := &Env{Exec: func(_ Ctx, argv ...string) (string, error) {
		cmds = append(cmds, strings.Join(argv, " "))
		switch strings.Join(argv[:3], " ") {
		case "docker system df":
			if removed {
				return "Containers\t100MB (10%)\n", nil
			}
			return "Containers\t300MB (30%)\nBuild Cache\t2GB\n", nil
		case "docker ps -a":
			return a + "\tweb\tnginx:latest\tExited (0) 3 days ago\n" +
				"-f\tevil\tx\ty\n" + // never trusted as an ID
				b + "\tjob\talpine\tCreated\n", nil
		case "docker rm --":
			removed = true
		}
		return "", nil
	}}
	ctx := context.Background()
	items, err := dockerStoppedList(ctx, e)
	if err != nil || len(items) != 2 || items[0].ID != a || !strings.Contains(items[0].Label, "web") || !strings.Contains(items[0].Label, "nginx:latest") {
		t.Fatalf("list: %v %+v", err, items)
	}
	if n, _ := dockerBuildCacheSize(ctx, e); n != 2_000_000_000 {
		t.Fatalf("build cache size %d", n)
	}

	// Dry run: the estimate, and nothing removed.
	e.DryRun, e.Items, cmds = true, items, nil
	if n, _ := dockerRemoveStopped(ctx, e); n != 300_000_000 || strings.Contains(strings.Join(cmds, "|"), "docker rm") {
		t.Fatalf("dry run: %d %v", n, cmds)
	}

	// Only the confirmed containers are removed; bogus IDs never reach docker.
	e.DryRun, e.Items, cmds = false, []Item{items[0], {ID: "--force", Label: "x"}}, nil
	n, err := dockerRemoveStopped(ctx, e)
	if err != nil || n != 200_000_000 {
		t.Fatalf("remove: %d %v", n, err)
	}
	var rm []string
	for _, c := range cmds {
		if strings.HasPrefix(c, "docker rm") {
			rm = append(rm, c)
		}
	}
	if len(rm) != 1 || rm[0] != "docker rm -- "+a {
		t.Fatalf("rm commands: %v", rm)
	}
	if e.Items = nil; true {
		if n, _ := dockerRemoveStopped(ctx, e); n != 0 {
			t.Fatal("nothing confirmed must remove nothing")
		}
	}
}
