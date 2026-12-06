package mise

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/flatpark/rpak/internal/installation"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// deploy makes an installed app (or runtime) as flatpak lays it out, with
// the "current" link for an app.
func deploy(t *testing.T, base, kind, id, arch, branch, meta string) {
	t.Helper()
	write(t, filepath.Join(base, kind, id, arch, branch, "active", "metadata"), meta)
	if kind == "app" {
		if err := os.Symlink(filepath.Join(arch, branch), filepath.Join(base, kind, id, "current")); err != nil {
			t.Fatal(err)
		}
	}
}

const usesMise = `[Application]
name=com.example.Editor
runtime=org.gnome.Platform/x86_64/49

[Extension org.flatpark.Mise]
directory=lib/flatpark-mise
version=1
`

func TestUses(t *testing.T) {
	if v, ok := Uses(usesMise); !ok || v != "1" {
		t.Errorf("got %q, %v", v, ok)
	}
	if _, ok := Uses("[Application]\nname=a.b.C\n\n[Extension org.flatpark.Mise.Other]\nversion=1\n"); ok {
		t.Error("another extension counted")
	}
}

func TestFind(t *testing.T) {
	user, system := t.TempDir(), t.TempDir()
	deploy(t, user, "app", "com.example.Editor", "x86_64", "stable", usesMise)
	deploy(t, user, "app", "com.example.Plain", "x86_64", "stable", "[Application]\nname=com.example.Plain\n")
	deploy(t, system, "app", "com.example.Agent", "x86_64", "stable", usesMise)
	// Also in the system installation: listed once, from the user's.
	deploy(t, system, "app", "com.example.Editor", "x86_64", "stable", usesMise)
	deploy(t, system, "runtime", Extension, "x86_64", "1", "[Runtime]\n")
	insts := []installation.Installation{{ID: "user", Path: user, User: true}, {ID: "default", Path: system}}

	got := Find(insts)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if a := got[0]; a.ID != "com.example.Agent" || a.Installation.Path != system || a.Arch != "x86_64" || a.Version != "1" || !a.ExtensionInstalled {
		t.Errorf("Agent: %+v", a)
	}
	if a := got[1]; a.ID != "com.example.Editor" || !a.Installation.User || !a.ExtensionInstalled {
		t.Errorf("Editor: %+v", a)
	}

	if a := Find(insts[:1]); len(a) != 1 || a[0].ExtensionInstalled {
		t.Errorf("without the system installation the extension is missing: %+v", a)
	}
}

func TestReadSwitch(t *testing.T) {
	user, system := t.TempDir(), t.TempDir()
	id := "com.example.Editor"
	if s := ReadSwitch(system, user, id, ""); s.Value != "" || s.Off() {
		t.Errorf("no overrides: %+v", s)
	}
	if s := ReadSwitch(system, user, id, "off"); !s.Off() || s.From != "" {
		t.Errorf("off by default: %+v", s)
	}
	write(t, filepath.Join(system, "overrides", id), "[Environment]\nFLATPARK_MISE=off\n")
	if s := ReadSwitch(system, user, id, ""); !s.Off() || s.From != filepath.Join(system, "overrides", id) {
		t.Errorf("system override: %+v", s)
	}
	// The user's global override comes before the system's of the app.
	write(t, filepath.Join(user, "overrides", "global"), "[Environment]\nFLATPARK_MISE=on\n")
	if s := ReadSwitch(system, user, id, ""); !s.Off() {
		t.Errorf("system app override over user global: %+v", s)
	}
	write(t, filepath.Join(user, "overrides", id), "[Context]\nshared=network;\n\n[Environment]\nFLATPARK_MISE=on\n")
	if s := ReadSwitch(system, user, id, ""); s.Off() || s.Value != "on" {
		t.Errorf("user app override: %+v", s)
	}
	if s := ReadSwitch(system, user, id, "off"); s.Off() {
		t.Errorf("user =on over the app's default off: %+v", s)
	}
	// flatpak override --unset-env leaves an empty value: unset, on.
	write(t, filepath.Join(user, "overrides", id), "[Environment]\nFLATPARK_MISE=\n")
	if s := ReadSwitch(system, user, id, ""); s.Off() || s.Value != "" {
		t.Errorf("unset: %+v", s)
	}
	if s := ReadSwitch(system, user, "../overrides/global", ""); s.Value != "" {
		t.Errorf("path as id: %+v", s)
	}
}

func TestOff(t *testing.T) {
	for v, want := range map[string]bool{"off": true, "0": true, "false": true, "no": true, "": false, "on": false, "OFF": false} {
		if Off(v) != want {
			t.Errorf("%q: %v", v, !want)
		}
	}
}

func TestTools(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "installs", "node", "24.11.0", "bin", "node"), "x")
	write(t, filepath.Join(dir, "installs", "node", ".mise.backend"), "core:node")
	write(t, filepath.Join(dir, "installs", "uv", "0.13.13", "uv"), "x")
	write(t, filepath.Join(dir, "installs", "uv", "0.12.0", "uv"), "x")
	for _, link := range []string{"latest", "24"} {
		if err := os.Symlink("24.11.0", filepath.Join(dir, "installs", "node", link)); err != nil {
			t.Fatal(err)
		}
	}
	want := []Tool{{"node", "24.11.0"}, {"uv", "0.12.0"}, {"uv", "0.13.13"}}
	if got := Tools(dir); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := Tools(filepath.Join(dir, "missing")); got != nil {
		t.Errorf("missing: %v", got)
	}
	if Size(dir) <= 0 || Size(filepath.Join(dir, "missing")) != 0 {
		t.Error("Size")
	}
}
