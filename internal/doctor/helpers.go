package doctor

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// HelperTimeout bounds each --version doctor runs.
const HelperTimeout = 5 * time.Second

// helperInfo is a host program that flatpak or the apps depend on, and its
// version as the program gives it.
type helperInfo struct {
	label   string // what it is to flatpak: "bwrap", "portal backend"
	name    string // the program looked for, for "not found"
	path    string // as shown, "" if not found
	run     string // the file run for --version
	how     string // why this one, when not the usual place: "FLATPAK_BWRAP"
	version string // the first line of its --version
	err     error  // running --version
	asked   bool   // whether --version was run at all
}

// versionable are the portal programs known to print their version and
// exit on --version. Any other backend is not run: one that does not know
// the option could start as a second instance instead.
var versionable = map[string]bool{
	"xdg-desktop-portal":          true,
	"xdg-desktop-portal-gtk":      true,
	"xdg-desktop-portal-gnome":    true,
	"xdg-desktop-portal-kde":      true,
	"xdg-desktop-portal-hyprland": true,
}

// helpers collects the sandbox helpers flatpak runs (bwrap, the D-Bus
// proxy) and the running portal programs, with their versions.
func (d *doctor) helpers(portals map[string]string) []helperInfo {
	out := []helperInfo{
		d.flatpakHelper("bwrap", "FLATPAK_BWRAP", "flatpak-bwrap", "bwrap"),
		d.flatpakHelper("D-Bus proxy", "FLATPAK_DBUSPROXY", "flatpak-dbus-proxy", "xdg-dbus-proxy"),
	}
	names := sortedKeys(portals)
	for _, name := range names {
		label := "portal backend"
		if name == "xdg-desktop-portal" {
			label = "portal"
		}
		h := helperInfo{label: label, name: name, path: portals[name], run: d.path(portals[name])}
		if versionable[name] && filepath.IsAbs(h.path) {
			h.asked = true
		}
		out = append(out, h)
	}
	var runs []func()
	for i := range out {
		h := &out[i]
		if !h.asked {
			continue
		}
		if d.cfg.Exec == nil {
			h.asked = false
			continue
		}
		runs = append(runs, func() {
			b, err := d.cfg.Exec(d.ctx, h.run, "--version")
			h.version, h.err = firstLine(b), err
		})
	}
	parallel(runs...)
	return out
}

// flatpakHelper finds the program flatpak runs as it does: the environment
// variable, else the copy flatpak bundles in its libexec directory, else the
// distribution's program in PATH.
func (d *doctor) flatpakHelper(label, env, bundled, system string) helperInfo {
	h := helperInfo{label: label, name: system, asked: true}
	if v := d.getenv(env); v != "" {
		h.path, h.run, h.how = v, v, env
		return h
	}
	if d.cfg.Flatpak != "" {
		flatpak := d.cfg.Flatpak
		if real, err := filepath.EvalSymlinks(flatpak); err == nil {
			flatpak = real
		}
		p := filepath.Join(filepath.Dir(filepath.Dir(flatpak)), "libexec", bundled)
		if isExecutable(p) {
			h.path, h.run = p, p
			return h
		}
	}
	for _, dir := range filepath.SplitList(d.getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		p := filepath.Join(dir, system)
		if isExecutable(d.path(p)) {
			h.path, h.run = p, d.path(p)
			return h
		}
	}
	h.asked = false
	return h
}

func isExecutable(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

func firstLine(b []byte) string {
	line, _, _ := bytes.Cut(bytes.TrimSpace(b), []byte("\n"))
	s := strings.TrimSpace(string(line))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// helperItems are the lines for the helpers, in the System section.
func (d *doctor) helperItems(s *builder, hs []helperInfo) {
	for _, h := range hs {
		how := ""
		if h.how != "" {
			how = "  (from " + h.how + ")"
		}
		switch {
		case h.path == "":
			s.add("%s: %s not found beside flatpak or in PATH", h.label, h.name)
		case h.err != nil:
			s.add("%s: %s --version: %v%s", h.label, h.path, h.err, how)
		case !h.asked:
			s.add("%s: %s  (version not read)%s", h.label, h.path, how)
		case h.version == "":
			s.add("%s: %s  (--version printed nothing)%s", h.label, h.path, how)
		default:
			s.add("%s: %s  %s%s", h.label, h.version, h.path, how)
		}
	}
}

// execVersion runs path with args, stdin closed and stderr dropped, and
// returns its standard output.
func execVersion(ctx context.Context, path string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, HelperTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	return cmd.Output()
}
