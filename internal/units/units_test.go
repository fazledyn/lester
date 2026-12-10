package units

import "testing"

func TestBytes(t *testing.T) {
	cases := map[int64]string{
		0:                   "0 B",
		1023:                "1023 B",
		1024:                "1.0 KiB",
		1536:                "1.5 KiB",
		5 << 20:             "5.0 MiB",
		(1 << 30) * 12 / 10: "1.2 GiB",
		500 << 30:           "500 GiB",
		-2048:               "-2.0 KiB",
	}
	for in, want := range cases {
		if got := Bytes(in); got != want {
			t.Errorf("Bytes(%d) = %q, want %q", in, got, want)
		}
	}
}
