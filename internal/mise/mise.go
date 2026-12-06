// Package mise finds the installed apps that come with mise, the FlatPark
// shared extension org.flatpark.Mise (flatpark docs/packagers/toolchains.md
// and docs/users/mise.md), and reads what they have: whether mise is
// switched on, and the tools installed with it.
package mise

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/flatpark/rpak/internal/installation"
	"github.com/flatpark/rpak/internal/metadata"
)

// Extension is the id of the shared extension.
const Extension = "org.flatpark.Mise"

// SwitchVar is the environment variable that switches mise off in an app
// (FLATPARK_MISE=off, set with flatpak override --env), read by the
// extension's bin/mise.
const SwitchVar = "FLATPARK_MISE"

// Off reports whether value switches mise off, as the extension's bin/mise
// reads it: off, 0, false or no. Unset or empty is on.
func Off(value string) bool {
	switch value {
	case "off", "0", "false", "no":
		return true
	}
	return false
}

// App is an installed app that declares the extension point.
type App struct {
	ID   string
	Arch string
	// Installation is where the app is installed (the first one, in the
	// order flatpak run searches them).
	Installation installation.Installation
	// Version is the extension point's version, the extension's branch.
	Version string
	// ExtensionInstalled is whether org.flatpark.Mise of that branch and
	// arch is installed in some installation.
	ExtensionInstalled bool
	// Default is FLATPARK_MISE as the app's own metadata sets it
	// (finish-args --env), "" if it does not: an app may come with mise
	// switched off.
	Default string
}

// Uses reports whether the metadata of a deployed app declares the
// extension point, and with which version (the branch of the extension it
// mounts; flatpak defaults it to the app's runtime branch, which this
// extension does not follow, so packages name it).
func Uses(metadataText string) (version string, ok bool) {
	for _, g := range metadata.KeyFile(metadataText) {
		if g.Name == "Extension "+Extension {
			return g.Values["version"], true
		}
	}
	return "", false
}

// Find returns the apps installed in insts (as installation.Env.All() lists
// them) that come with mise, sorted by id. An app installed in several
// installations, or with several branches, is listed once: the first
// installation, the deployment its "current" link points to.
func Find(insts []installation.Installation) []App {
	seen := map[string]bool{}
	var out []App
	for _, inst := range insts {
		entries, err := os.ReadDir(filepath.Join(inst.Path, "app"))
		if err != nil {
			continue
		}
		for _, e := range entries {
			id := e.Name()
			if seen[id] {
				continue
			}
			current := filepath.Join(inst.Path, "app", id, "current")
			target, err := filepath.EvalSymlinks(current)
			if err != nil {
				continue
			}
			text, err := os.ReadFile(filepath.Join(target, "active", "metadata"))
			if err != nil {
				continue
			}
			version, ok := Uses(string(text))
			if !ok {
				continue
			}
			seen[id] = true
			var def string
			for _, g := range metadata.KeyFile(string(text)) {
				if g.Name == "Environment" {
					def = g.Values[SwitchVar]
				}
			}
			arch := filepath.Base(filepath.Dir(target))
			out = append(out, App{
				ID:                 id,
				Arch:               arch,
				Installation:       inst,
				Version:            version,
				Default:            def,
				ExtensionInstalled: extensionInstalled(insts, arch, version),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func extensionInstalled(insts []installation.Installation, arch, version string) bool {
	if version == "" {
		return false
	}
	for _, inst := range insts {
		if _, err := os.Stat(filepath.Join(inst.Path, "runtime", Extension, arch, version, "active")); err == nil {
			return true
		}
	}
	return false
}

// Switch is the value of FLATPARK_MISE an app runs with, and where it
// comes from. Value is "" if nothing sets it.
type Switch struct {
	Value string
	// From is the override file that sets it, "" for the app's own
	// metadata.
	From string
}

// Off reports whether the switch is off.
func (s Switch) Off() bool { return Off(s.Value) }

// ReadSwitch works out FLATPARK_MISE for app id, which sets it to def in
// its metadata ("" if not), with the overrides of the default system
// installation and the user installation (systemBase, userBase) on top,
// merged the way flatpak run merges them: the system global override, the
// user global one, the system override of the app, the user's, each later
// one winning. An empty value (flatpak override
// --unset-env) is unset.
func ReadSwitch(systemBase, userBase, id, def string) Switch {
	s := Switch{Value: def}
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\x00") {
		return s
	}
	for _, f := range []string{
		filepath.Join(systemBase, "overrides", "global"),
		filepath.Join(userBase, "overrides", "global"),
		filepath.Join(systemBase, "overrides", id),
		filepath.Join(userBase, "overrides", id),
	} {
		text, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, g := range metadata.KeyFile(string(text)) {
			if g.Name != "Environment" {
				continue
			}
			if v, ok := g.Values[SwitchVar]; ok {
				s = Switch{Value: v, From: f}
			}
		}
	}
	if s.Value == "" {
		return Switch{}
	}
	return s
}

// Tool is a version of a tool installed with mise.
type Tool struct {
	Name, Version string
}

func (t Tool) String() string { return t.Name + "@" + t.Version }

// DataDir is where mise keeps an app's tools: /var/data/mise in the sandbox
// (the extension's bin/mise sets MISE_DATA_DIR to it).
func DataDir(home, id string) string {
	return filepath.Join(home, ".var", "app", id, "data", "mise")
}

// ConfigDir is the app's mise config ($XDG_CONFIG_HOME/mise in the
// sandbox).
func ConfigDir(home, id string) string {
	return filepath.Join(home, ".var", "app", id, "config", "mise")
}

// Tools lists the tools installed in a mise data directory:
// installs/TOOL/VERSION. The links mise makes beside the versions (latest,
// 24 → 24.11.0) and its own files (.mise.backend) are left out.
func Tools(dataDir string) []Tool {
	tools, err := os.ReadDir(filepath.Join(dataDir, "installs"))
	if err != nil {
		return nil
	}
	var out []Tool
	for _, t := range tools {
		if !t.IsDir() || strings.HasPrefix(t.Name(), ".") {
			continue
		}
		versions, err := os.ReadDir(filepath.Join(dataDir, "installs", t.Name()))
		if err != nil {
			continue
		}
		for _, v := range versions {
			if v.IsDir() && !strings.HasPrefix(v.Name(), ".") {
				out = append(out, Tool{Name: t.Name(), Version: v.Name()})
			}
		}
	}
	return out
}

// Size is the disk space the files under dir take, without following
// links, as du counts it; 0 if it does not exist.
func Size(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok {
				total += st.Blocks * 512
			} else if d.Type().IsRegular() {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}
