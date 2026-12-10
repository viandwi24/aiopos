package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMigrationsOrderAndChecksum(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "0002_b.sql", "select 2;")
	write(t, dir, "0001_a.sql", "select 1;")
	write(t, dir, "README.md", "ignored")
	ms, err := LoadMigrations(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || ms[0].Version != "0001" || ms[1].Name != "b" || ms[0].Checksum == ms[1].Checksum {
		t.Fatalf("got %+v", ms)
	}
}

func TestLoadMigrationsRejectsBadSets(t *testing.T) {
	cases := map[string]map[string]string{
		"gap":       {"0001_a.sql": "x", "0003_c.sql": "x"},
		"duplicate": {"0001_a.sql": "x", "0001_b.sql": "x"},
		"bad name":  {"0001_a.sql": "x", "2_oops.sql": "x"},
		"no start":  {"0002_a.sql": "x"},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for f, b := range files {
				write(t, dir, f, b)
			}
			if _, err := LoadMigrations(dir); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

// Migrations 0001 (tables) and 0002 (RLS, triggers) are the reviewed draft schema, split in two to
// stay under the file size budget. If the draft changes, the change belongs in a new migration, and
// docs/architecture/schema.sql is updated to match in the same PR; never edit these two.
func TestFirstMigrationsAreTheDraftSchema(t *testing.T) {
	dir, err := FindMigrationsDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var mig []byte
	for _, name := range []string{"0001_schema.sql", "0002_rls.sql"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		mig = append(mig, b...)
	}
	draft, err := os.ReadFile(filepath.Join(dir, "..", "..", "docs", "architecture", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(mig) != string(draft) {
		t.Fatal("db/migrations/0001_schema.sql + 0002_rls.sql differ from docs/architecture/schema.sql; " +
			"never edit them, add a migration and update the doc to match")
	}
}

func TestFindMigrationsDirFailsClearly(t *testing.T) {
	if _, err := FindMigrationsDir(t.TempDir()); err == nil || !strings.Contains(err.Error(), "MIGRATIONS_DIR") {
		t.Fatalf("got %v", err)
	}
}
