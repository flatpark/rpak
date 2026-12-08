package app

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/flatpark/rpak/internal/args"
	"github.com/flatpark/rpak/internal/clean"
	"github.com/flatpark/rpak/internal/installation"
)

// uninstallCommand is "rpak uninstall": argv is rpak's command line,
// argv[i] "uninstall". Deleting an app's data is made a question, or, with
// --delete-data, an answer (see uninstallPlan).
func uninstallCommand(argv []string, i int) int {
	flatpakArgv, deleteIDs := uninstallPlan(argv, i, isTerminal(os.Stdin) && isTerminal(os.Stdout), underSudo())
	if deleteIDs == nil {
		return passthrough(flatpakArgv)
	}
	return uninstallDeletingData(flatpakArgv, deleteIDs)
}

// uninstallPlan works out the flatpak command line for "rpak uninstall"
// and, if rpak is to delete the data itself, of which apps (nil if not).
//
//   - With --delete-data, rpak takes it as the answer to flatpak's "Delete
//     data for APP? [y/n]": it runs flatpak without it, so that flatpak
//     asks only whether to uninstall, and returns the apps named, whose
//     data it deletes once flatpak has uninstalled them.
//   - Without it, on a terminal, it adds --delete-data, after which flatpak
//     1.18 asks that question for each app named, once it is uninstalled
//     (and not at all if the uninstall is declined or fails). Not for
//     runtimes alone (--runtime, or only runtime/ refs). A partial name
//     ("strata"), which flatpak matches against the installed refs on a
//     terminal, counts as an app: flatpak asks about whatever it resolves
//     to, so a partial name that turns out to be a runtime gets the
//     question too.
//   - With --delete-data and a partial name, rpak cannot know which apps
//     will be uninstalled: argv is used unchanged, and flatpak asks.
//
// argv is used unchanged under sudo (whose home is not the user's, or not
// clearly), when flatpak asks nothing (-y, --noninteractive), for --help,
// without refs, and for --all and --unused, with which --delete-data also
// deletes the data of every app that is not installed.
func uninstallPlan(argv []string, i int, terminal, sudo bool) ([]string, []string) {
	rest := argv[i+1:]
	parsed := args.Parse("uninstall", rest)
	if sudo || parsed.AssumeYes || parsed.SkipReason != "" || len(parsed.Positionals) == 0 {
		return argv, nil
	}
	deleteData, runtimeOpt := false, false
	for _, arg := range rest {
		if arg == "--" {
			break
		}
		switch arg {
		case "--all", "--unused":
			return argv, nil
		case "--delete-data":
			deleteData = true
		case "--runtime":
			runtimeOpt = true
		}
	}
	var ids []string
	partial := false
	if !runtimeOpt {
		ids, partial = appIDs(parsed.Positionals)
	}

	if deleteData {
		if len(ids) == 0 || partial {
			return argv, nil
		}
		out := append([]string{}, argv[:i+1]...)
		for j, arg := range rest {
			if arg == "--" {
				out = append(out, rest[j:]...)
				break
			}
			if arg != "--delete-data" {
				out = append(out, arg)
			}
		}
		return out, ids
	}
	if !terminal || (len(ids) == 0 && !partial) {
		return argv, nil
	}
	out := make([]string, 0, len(argv)+1)
	out = append(out, argv[:i+1]...)
	out = append(out, "--delete-data")
	return append(out, rest...), nil
}

// appIDs are the IDs of the apps among flatpak uninstall's REFs: app/ID/...,
// or ID, ID//BRANCH, ID/ARCH/BRANCH; runtime/ refs are left out. partial
// reports a REF without "/" or "." (flatpak_allow_fuzzy_matching), which
// flatpak matches against the installed refs on a terminal, except the
// BRANCH of the old "NAME BRANCH" form.
func appIDs(refs []string) (ids []string, partial bool) {
	seen := map[string]bool{}
	for j, ref := range refs {
		if strings.HasPrefix(ref, "runtime/") {
			continue
		}
		ref = strings.TrimPrefix(ref, "app/")
		id, _, _ := strings.Cut(ref, "/")
		if !strings.Contains(id, ".") {
			if !strings.Contains(ref, "/") && !(len(refs) == 2 && j == 1 && strings.Contains(refs[0], ".")) {
				partial = true
			}
			continue
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, partial
}

// uninstallDeletingData runs flatpak uninstall (argv, rpak's command line
// without --delete-data) and, if it succeeds, deletes the data of the apps
// ids as "rpak clean --delete-data" does, except for an app that is still
// installed somewhere. It returns flatpak's exit code, or 1 if a deletion
// failed.
func uninstallDeletingData(argv []string, ids []string) int {
	flatpak := flatpakPath()
	if os.Getenv("RPAK_DRY_RUN") == "1" {
		fmt.Fprintf(os.Stderr, "rpak: dry run, would run: %s\n", shellQuote(append([]string{flatpak}, argv...)))
		fmt.Fprintf(os.Stderr, "rpak: dry run, then would delete the data of %s\n", strings.Join(ids, ", "))
		return 0
	}
	if code := runChild(flatpak, argv); code != 0 {
		return code
	}

	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "rpak: not deleting the data: %v\n", err)
		return 1
	}
	var paths []string
	userBase := ""
	for _, inst := range (installation.Env{}).All() {
		paths = append(paths, inst.Path)
		if inst.User {
			userBase = inst.Path
		}
	}
	found := map[string]clean.AppData{}
	for _, a := range clean.UninstalledAppData(home, userBase, paths) {
		found[a.ID] = a
	}
	code := 0
	for _, id := range ids {
		if clean.Installed(id, paths) {
			fmt.Fprintf(os.Stderr, "rpak: %s is still installed, keeping its data\n", id)
			continue
		}
		a, ok := found[id]
		if ok {
			if err := clean.RemoveAppData(home, userBase, paths, a); err != nil {
				fmt.Fprintf(os.Stderr, "rpak: %v\n", err)
				code = 1
				continue
			}
		}
		if err := resetPermissions(id); err != nil {
			fmt.Fprintf(os.Stderr, "rpak: cannot reset the permissions of %s: %v\n", id, err)
			code = 1
		}
		switch {
		case a.Data:
			fmt.Fprintf(os.Stderr, "rpak: deleted the data of %s (%s, %s)\n", id, filepath.Join("~/.var/app", id), humanSize(a.Size))
		case a.Override:
			fmt.Fprintf(os.Stderr, "rpak: deleted the override and permissions of %s\n", id)
		default:
			fmt.Fprintf(os.Stderr, "rpak: %s had no data; reset its permissions\n", id)
		}
	}
	return code
}

// runChild runs flatpak with argv (its argv[0] "flatpak") on rpak's stdio
// and returns its exit code. The terminal's signals reach it directly; the
// ones sent to rpak alone are passed on, and rpak waits for it either way.
func runChild(flatpak string, argv []string) int {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	cmd := exec.Command(flatpak, argv...)
	cmd.Args[0] = "flatpak"
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "rpak: cannot run flatpak: %v\n", err)
		return 127
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-signals:
				if sig != syscall.SIGINT { // the terminal sent SIGINT to flatpak too
					_ = cmd.Process.Signal(sig)
				}
			case <-done:
				return
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	if cmd.ProcessState != nil {
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return cmd.ProcessState.ExitCode()
	}
	fmt.Fprintf(os.Stderr, "rpak: flatpak: %v\n", err)
	return 1
}
