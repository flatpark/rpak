// Package patches reads what `rpak patch` changed about installed apps,
// for programs that show it (Parkland): the patches file
// <installation>/rpak/patches.json. Only rpak writes the file; this
// package only reads it.
//
// The file is
//
//	{"version": 1, "apps": {"app/ID/ARCH/BRANCH": {"force-runtime": {...}, "extra-data": {...}}}}
//
// with one entry per kind of patch an app has. Kinds rpak adds later stay
// version 1: Load lists them in App.Other. A record may name an app that
// is no longer installed (uninstalled with flatpak); rpak forgets it the
// next time it runs, so callers match records against installed refs.
package patches

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Version is the version of the file this package reads.
const Version = 1

// Kinds of patch.
const (
	KindForceRuntime = "force-runtime"
	KindExtraData    = "extra-data"
)

// Methods of forcing a runtime.
const (
	// MethodPatch: the deployed app's metadata file is rewritten in place;
	// the app keeps its origin remote and commit.
	MethodPatch = "patch"
	// MethodReexport: the app is reexported into rpak's local repository
	// and installed from the remote rpak-local.
	MethodReexport = "reexport"
)

// LocalRemote is the remote reexported apps are installed from.
const LocalRemote = "rpak-local"

// Path is the patches file of an installation (a flatpak installation
// directory such as ~/.local/share/flatpak).
func Path(installation string) string {
	return filepath.Join(installation, "rpak", "patches.json")
}

// ForceRuntime is a forced runtime (rpak patch --force-runtime).
type ForceRuntime struct {
	// Target is the --force-runtime value as given: "" or latest, a
	// branch, or a runtime ID/ARCH/BRANCH.
	Target string `json:"target"`
	// Remote is the upstream remote the app comes from.
	Remote string `json:"remote"`
	Method string `json:"method"`
	// Original is the runtime upstream built the app for (ID/ARCH/BRANCH),
	// Runtime the one rpak made it run on.
	Original string `json:"original_runtime"`
	Runtime  string `json:"runtime"`
	// Upstream is the upstream commit last reexported (reexport only).
	Upstream string `json:"upstream_commit,omitempty"`
}

// File is an extra-data file.
type File struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Source is a replaced extra-data source: the file it is downloaded as
// now, and Base, upstream's file when it was replaced.
type Source struct {
	Name string `json:"name"`
	File
	Base File `json:"base"`
}

// ExtraData are replaced extra-data sources (rpak patch --extra-data).
// The app is always reexported.
type ExtraData struct {
	Remote   string   `json:"remote"`
	Upstream string   `json:"upstream_commit"`
	Sources  []Source `json:"sources"`
}

// App is the patches of one app.
type App struct {
	// Ref is the app's full ref, app/ID/ARCH/BRANCH.
	Ref          string
	ForceRuntime *ForceRuntime
	ExtraData    *ExtraData
	// Other are the kinds this package does not know, sorted.
	Other []string
}

// ID is the app's id.
func (a App) ID() string {
	if parts := strings.Split(a.Ref, "/"); len(parts) == 4 {
		return parts[1]
	}
	return a.Ref
}

// Remote is the upstream remote the app comes from ("" unknown).
func (a App) Remote() string {
	if a.ForceRuntime != nil && a.ForceRuntime.Remote != "" {
		return a.ForceRuntime.Remote
	}
	if a.ExtraData != nil {
		return a.ExtraData.Remote
	}
	return ""
}

type file struct {
	Version int                                   `json:"version"`
	Apps    map[string]map[string]json.RawMessage `json:"apps"`
}

// Load reads an installation's patches, sorted by ref. A missing file
// has none; a file of another version is an error.
func Load(installation string) ([]App, error) {
	path := Path(installation)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Version != Version {
		return nil, fmt.Errorf("%s: unknown version %d", path, f.Version)
	}
	var out []App
	for ref, kinds := range f.Apps {
		a := App{Ref: ref}
		for kind, raw := range kinds {
			switch kind {
			case KindForceRuntime:
				var r ForceRuntime
				if err := json.Unmarshal(raw, &r); err != nil {
					return nil, fmt.Errorf("%s: %s: %w", path, ref, err)
				}
				a.ForceRuntime = &r
			case KindExtraData:
				var r ExtraData
				if err := json.Unmarshal(raw, &r); err != nil {
					return nil, fmt.Errorf("%s: %s: %w", path, ref, err)
				}
				if len(r.Sources) > 0 { // rpak ignores an empty one
					a.ExtraData = &r
				}
			default:
				a.Other = append(a.Other, kind)
			}
		}
		if a.ForceRuntime == nil && a.ExtraData == nil && len(a.Other) == 0 {
			continue
		}
		sort.Strings(a.Other)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
	return out, nil
}
