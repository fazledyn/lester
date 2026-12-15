package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/fazledyn/lester/internal/catalog"
	"github.com/fazledyn/lester/internal/cleaner"
)

func TestConfirmExtreme(t *testing.T) {
	tg := catalog.ByID("containers.docker-stopped")
	ext := []*cleaner.Result{{Target: tg, ID: tg.ID, Name: tg.Name, Risk: tg.Risk, Bytes: 1 << 20, Selected: true,
		Items: []catalog.Item{{ID: "abc", Label: "web  (nginx:latest)  Exited (0) 3 days ago"}}}}
	ctx := context.Background()
	code := func(err error) int {
		var e *exitError
		if errors.As(err, &e) {
			return e.code
		}
		return 0
	}

	// --yes alone is not enough.
	if err := confirmExtreme(ctx, &bytes.Buffer{}, strings.NewReader(""), ext, true, false); code(err) != ExitAborted || !strings.Contains(err.Error(), "--extreme") {
		t.Fatalf("--yes without --extreme: %v", err)
	}
	if err := confirmExtreme(ctx, &bytes.Buffer{}, strings.NewReader(""), ext, true, true); err != nil {
		t.Fatalf("--yes --extreme: %v", err)
	}
	// Interactive: every container is listed, and only y goes ahead.
	for answer, ok := range map[string]bool{"y\n": true, "yes\n": true, "\n": false, "n\n": false} {
		var out bytes.Buffer
		err := confirmExtreme(ctx, &out, strings.NewReader(answer), ext, false, false)
		if (err == nil) != ok {
			t.Fatalf("answer %q: %v", answer, err)
		}
		if !strings.Contains(out.String(), "web  (nginx:latest)") || !strings.Contains(out.String(), "stopped containers") {
			t.Fatalf("prompt does not list the containers:\n%s", out.String())
		}
	}
}
