package fsutil

import (
	"strings"
	"testing"
)

func TestLongPath(t *testing.T) {
	short := `C:\Users\u\AppData\Local\Temp\x`
	if LongPath(short) != short {
		t.Error("short paths must be unchanged")
	}
	long := `C:\` + strings.Repeat(`abcdefghij\`, 30) + "f.txt"
	if got := LongPath(long); got != `\\?\`+long {
		t.Errorf("got %s", got)
	}
	unc := `\\server\share\` + strings.Repeat(`abcdefghij\`, 30)
	if got := LongPath(unc); !strings.HasPrefix(got, `\\?\UNC\server\share\`) {
		t.Errorf("UNC: %s", got)
	}
	if LongPath(`\\?\`+long) != `\\?\`+long {
		t.Error("already prefixed paths must be unchanged")
	}
}
