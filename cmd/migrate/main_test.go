package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMalformedCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"upgrade"}, {"create"}, {"create", "a", "b"}, {"up", "extra"}} {
		var errOut bytes.Buffer
		if code := run(context.Background(), args, &bytes.Buffer{}, &errOut); code != 2 {
			t.Errorf("%q: code = %d, want 2", args, code)
		}
		if !strings.Contains(errOut.String(), "usage:") {
			t.Errorf("%q: the usage must be shown", args)
		}
	}
}

func TestCreateWritesMigration(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, migrationsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)

	var out bytes.Buffer
	if code := run(context.Background(), []string{"create", "create_routes"}, &out, &bytes.Buffer{}); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if _, err := os.Stat(filepath.Join(migrationsDir, "00001_create_routes.sql")); err != nil || !strings.Contains(out.String(), "00001_create_routes.sql") {
		t.Errorf("the migration was not created: %v, output %q", err, out.String())
	}

	if code := run(context.Background(), []string{"create", "Invalid Name"}, &bytes.Buffer{}, &bytes.Buffer{}); code != 1 {
		t.Errorf("an invalid name must exit with code 1, got %d", code)
	}
}
