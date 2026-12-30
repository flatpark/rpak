package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flatpark/rpak/internal/installation"
)

// rebaseFixture is a deploy file of io.github.rokartur.rscode with
// previous-ids [com.rokartur.rscode], as flatpak 1.18 wrote it.
const (
	rebaseOld = "com.rokartur.rscode"
	rebaseNew = "io.github.rokartur.rscode"
)

func deployApp(t *testing.T, path, id string, withDeploy bool) {
	t.Helper()
	dir := filepath.Join(path, "app", id, "x86_64", "stable", "active")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !withDeploy {
		return
	}
	data, err := os.ReadFile(filepath.Join("..", "gvariant", "testdata", "previous-ids.deploy"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "deploy"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeOverride(t *testing.T, path, id, text string) {
	t.Helper()
	dir := filepath.Join(path, "overrides")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readOverride(path, id string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(path, "overrides", id))
	return string(data), err == nil
}

// rebase runs one replacement: setup prepares the installation before
// flatpak, the old app is then uninstalled and the new one deployed.
func rebase(t *testing.T, setup func(path string), oldStays bool) (string, string) {
	t.Helper()
	path := t.TempDir()
	deployApp(t, path, rebaseOld, false)
	if setup != nil {
		setup(path)
	}
	insts := []installation.Installation{{Path: path, User: true}}
	before := snapshotApps(insts)
	if !oldStays {
		if err := os.RemoveAll(filepath.Join(path, "app", rebaseOld)); err != nil {
			t.Fatal(err)
		}
	}
	deployApp(t, path, rebaseNew, true)
	var out bytes.Buffer
	migrateOverrides(insts, before, &out)
	return path, out.String()
}

func TestMigrateOverrideMoves(t *testing.T) {
	path, out := rebase(t, func(p string) { writeOverride(t, p, rebaseOld, "[Context]\nshared=network;\n") }, false)
	if text, ok := readOverride(path, rebaseNew); !ok || !strings.Contains(text, "shared=network;") {
		t.Errorf("new override %q %v", text, ok)
	}
	if _, ok := readOverride(path, rebaseOld); ok {
		t.Error("old override left")
	}
	if !strings.Contains(out, "moved the override of "+rebaseOld+" to "+rebaseNew) {
		t.Errorf("output %q", out)
	}
}

func TestMigrateOverrideKeepsExisting(t *testing.T) {
	path, out := rebase(t, func(p string) {
		writeOverride(t, p, rebaseOld, "old")
		writeOverride(t, p, rebaseNew, "new")
	}, false)
	if text, _ := readOverride(path, rebaseNew); text != "new" {
		t.Errorf("new override overwritten: %q", text)
	}
	if text, _ := readOverride(path, rebaseOld); text != "old" {
		t.Errorf("old override %q", text)
	}
	if !strings.Contains(out, "already has an override") || !strings.Contains(out, filepath.Join(path, "overrides", rebaseOld)) {
		t.Errorf("output %q", out)
	}
}

func TestMigrateOverrideNothingToDo(t *testing.T) {
	// No override of the old app.
	if _, out := rebase(t, nil, false); out != "" {
		t.Errorf("no override: output %q", out)
	}
	// The old app is still installed: flatpak did not replace it.
	path, out := rebase(t, func(p string) { writeOverride(t, p, rebaseOld, "old") }, true)
	if _, ok := readOverride(path, rebaseOld); !ok || out != "" {
		t.Errorf("old app installed: moved, output %q", out)
	}
	// The new app was installed before: no replacement in this run.
	path, out = rebase(t, func(p string) {
		writeOverride(t, p, rebaseOld, "old")
		deployApp(t, p, rebaseNew, true)
	}, false)
	if _, ok := readOverride(path, rebaseOld); !ok || out != "" {
		t.Errorf("new app installed before: moved, output %q", out)
	}
}

func TestMigrateOverrideNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	path, out := rebase(t, func(p string) {
		writeOverride(t, p, rebaseOld, "old")
		if err := os.Chmod(filepath.Join(p, "overrides"), 0o555); err != nil {
			t.Fatal(err)
		}
	}, false)
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(path, "overrides"), 0o755) })
	want := "sudo mv " + filepath.Join(path, "overrides", rebaseOld) + " " + filepath.Join(path, "overrides", rebaseNew)
	if !strings.Contains(out, want) {
		t.Errorf("output %q, want %q", out, want)
	}
}
