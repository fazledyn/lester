package platform

import "testing"

func TestDistroFamily(t *testing.T) {
	cases := map[[2]string]string{
		{"ubuntu", "debian"}:                     "debian",
		{"fedora", ""}:                           "fedora",
		{"rocky", "rhel centos fedora"}:          "fedora",
		{"endeavouros", "arch"}:                  "arch",
		{"opensuse-tumbleweed", "opensuse suse"}: "suse",
		{"alpine", ""}:                           "alpine",
		{"void", ""}:                             "other",
	}
	for in, want := range cases {
		if got := distroFamily(in[0], in[1]); got != want {
			t.Errorf("%v: got %q want %q", in, got, want)
		}
	}
}
