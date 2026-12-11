package version

import "testing"

func TestIsRelease(t *testing.T) {
	for v, want := range map[string]bool{
		"v1.2.3": true, "v0.1.0-rc.1": true, "(devel)": false, "": false,
		"v0.0.0-20261211064349-9e402665fb19":       false,
		"v0.0.0-20261211064349-9e402665fb19+dirty": false,
		"v1.2.4-0.20261211064349-9e402665fb19":     false,
	} {
		if got := isRelease(v); got != want {
			t.Errorf("isRelease(%q) = %v", v, got)
		}
	}
}
