package app

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/flatpark/rpak/internal/args"
	"github.com/flatpark/rpak/internal/gvariant"
	"github.com/flatpark/rpak/internal/installation"
)

// When an app reaches its end-of-life in favour of another ID
// (end-of-life-rebase) and the user lets flatpak replace it, flatpak
// installs the new app with the old ID in its deploy data ("previous-ids")
// and uninstalls the old one. It moves the data in ~/.var/app the first
// time the new app runs, but not the override: the permissions the user
// gave the old app would be lost, and its file left over. The user agreed
// to the replacement at flatpak's question, so rpak moves the override
// without asking again and says what it did.

// appSnapshot is, for each installation path, the IDs of the apps
// installed in it before flatpak ran. An installation that could not be
// read is missing: nothing is migrated in it.
type appSnapshot map[string]map[string]bool

// rebaseInstallations is the installations a transaction may replace apps
// in: those on the command line, else every one flatpak update goes
// through (FLATPAK_BUILTIN_FLAG_ALL_DIRS).
func rebaseInstallations(p args.Parsed) []installation.Installation {
	options := p.Installations
	if !p.ExplicitInstallation {
		options = nil
	}
	insts, _, err := installation.Env{}.Select(options, true)
	if err != nil {
		return nil
	}
	return insts
}

func snapshotApps(insts []installation.Installation) appSnapshot {
	s := appSnapshot{}
	for _, inst := range insts {
		if apps, err := installedApps(inst.Path); err == nil {
			s[inst.Path] = apps
		}
	}
	return s
}

// installedApps is the IDs of the apps with a deployment in the
// installation at path: <path>/app/ID/ARCH/BRANCH/active.
func installedApps(path string) (map[string]bool, error) {
	entries, err := os.ReadDir(filepath.Join(path, "app"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	apps := map[string]bool{}
	for _, e := range entries {
		if active, _ := filepath.Glob(filepath.Join(path, "app", e.Name(), "*", "*", "active")); len(active) > 0 {
			apps[e.Name()] = true
		}
	}
	return apps, nil
}

// previousIDs is the "previous-ids" of every deployment of app id.
func previousIDs(path, id string) []string {
	deploys, _ := filepath.Glob(filepath.Join(path, "app", id, "*", "*", "active", "deploy"))
	var out []string
	for _, f := range deploys {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		d, err := gvariant.ParseDeployData(data)
		if err != nil {
			continue
		}
		ids, _ := d.Strings("previous-ids")
		out = append(out, ids...)
	}
	return out
}

// migrateOverrides moves the override of every app that flatpak replaced
// since before was taken to the app that replaced it: an app installed now
// that was not before, with the old app in its previous-ids and the old
// app no longer installed.
func migrateOverrides(insts []installation.Installation, before appSnapshot, stderr io.Writer) {
	for _, inst := range insts {
		had, ok := before[inst.Path]
		if !ok {
			continue
		}
		now, err := installedApps(inst.Path)
		if err != nil {
			continue
		}
		for id := range now {
			if had[id] {
				continue
			}
			for _, old := range previousIDs(inst.Path, id) {
				if old == id || now[old] || !plainName(old) {
					continue
				}
				moveOverride(inst, old, id, stderr)
			}
		}
	}
}

// plainName reports whether id can be used as a file name in the
// overrides directory, as flatpak's own IDs always can.
func plainName(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsRune(id, '/')
}

func moveOverride(inst installation.Installation, old, id string, stderr io.Writer) {
	dir := filepath.Join(inst.Path, "overrides")
	from, to := filepath.Join(dir, old), filepath.Join(dir, id)
	if _, err := os.Lstat(from); err != nil {
		return
	}
	if _, err := os.Lstat(to); err == nil {
		fmt.Fprintf(stderr, "rpak: %s already has an override; left the one of %s, which it replaced, for you to merge: %s\n", id, old, from)
		return
	}
	err := os.Rename(from, to)
	switch {
	case err == nil:
		fmt.Fprintf(stderr, "rpak: moved the override of %s to %s, which replaced it\n", old, id)
	case errors.Is(err, fs.ErrPermission):
		fmt.Fprintf(stderr, "rpak: %s replaced %s; run \"sudo mv %s %s\" to keep its override\n", id, old, from, to)
	default:
		fmt.Fprintf(stderr, "rpak: warning: moving the override of %s to %s: %v\n", old, id, err)
	}
}
