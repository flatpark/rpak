package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/flatpark/rpak/internal/installation"
	"github.com/flatpark/rpak/internal/mise"
)

const miseUsage = `Usage: rpak mise [--user | --system | --installation=NAME]...
       rpak mise [RUN_OPTION...] APP_ID [MISE_ARGS...]
       rpak mise on|off [--user | --system | --installation=NAME] APP_ID...

Apps on FlatPark that run your tools (IDEs, coding agents) can come with
mise, the shared extension org.flatpark.Mise. Each app keeps its own
tools, in ~/.var/app/APP_ID; see https://flatpark.org/docs/users/mise/.

  rpak mise
      lists the installed apps that come with mise: whether it is on, the
      tools installed with it, and the space they take.
  rpak mise APP_ID [MISE_ARGS...]
      runs mise inside the app, "flatpak run --command=mise APP_ID
      MISE_ARGS...": "rpak mise APP_ID use -g node@24", "rpak mise APP_ID
      ls". Options before APP_ID go to flatpak run; give those that take
      a value as --name=VALUE.
  rpak mise off APP_ID...
      switches mise off for the apps: they run as if it weren't there,
      and keep the tools installed. "flatpak override --user
      --env=FLATPARK_MISE=off APP_ID"; the app has to be restarted.
  rpak mise on APP_ID...
      switches it back on (FLATPARK_MISE=on).

Options:
  -h, --help     show this help
`

// miseCommand is "rpak mise".
func miseCommand(argv []string, stdout, stderr io.Writer) int {
	if len(argv) > 0 && (argv[0] == "on" || argv[0] == "off") {
		return miseSwitchCommand(argv[0], argv[1:], stdout, stderr)
	}
	var options []string
	for i, arg := range argv {
		switch {
		case arg == "-h" || arg == "--help":
			fmt.Fprint(stdout, miseUsage)
			return 0
		case arg == "--":
			return miseRun(options, argv[i+1:], stderr)
		case strings.HasPrefix(arg, "-"):
			options = append(options, arg)
		default:
			return miseRun(options, argv[i:], stderr)
		}
	}
	return miseList(options, stdout, stderr)
}

// installationOption reports whether arg selects an installation, as
// installation.Env.Select takes them.
func installationOption(arg string) bool {
	return arg == "--user" || arg == "--system" || strings.HasPrefix(arg, "--installation=")
}

// miseApps are the installed apps that come with mise, in every
// installation.
func miseApps() []mise.App {
	return mise.Find(installation.Env{}.All())
}

// findMiseApp is the app id among apps; ok is false if it does not come
// with mise. installed says whether it is installed at all.
func findMiseApp(apps []mise.App, id string) (app mise.App, ok, installed bool) {
	for _, a := range apps {
		if a.ID == id {
			return a, true, true
		}
	}
	for _, inst := range (installation.Env{}).All() {
		if _, err := os.Stat(filepath.Join(inst.Path, "app", id, "current")); err == nil {
			return mise.App{}, false, true
		}
	}
	return mise.App{}, false, false
}

// miseSwitch is FLATPARK_MISE for the app: its own default, and the
// overrides of the default system installation and the user installation.
func miseSwitch(app mise.App) mise.Switch {
	env := installation.Env{}
	userBase := ""
	if user, err := env.User(); err == nil {
		userBase = user.Path
	}
	return mise.ReadSwitch(env.SystemDefault().Path, userBase, app.ID, app.Default)
}

// miseRun runs mise inside the app args[0] with args[1:], options going
// to flatpak run.
func miseRun(options, args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, "rpak mise: no app given\nSee \"rpak mise --help\".\n")
		return 2
	}
	id := args[0]
	setsSwitch := false
	for _, o := range options {
		if o == "--command" || strings.HasPrefix(o, "--command=") {
			fmt.Fprint(stderr, "rpak mise: the command is mise; leave out --command\n")
			return 2
		}
		if strings.HasPrefix(o, "--env="+mise.SwitchVar+"=") || o == "--unset-env="+mise.SwitchVar {
			setsSwitch = true
		}
	}
	app, ok, installed := findMiseApp(miseApps(), id)
	switch {
	case installed && !ok:
		fmt.Fprintf(stderr, "rpak mise: %s does not come with mise\n", id)
		return 1
	case ok && !app.ExtensionInstalled:
		fmt.Fprintf(stderr, "rpak mise: %s needs %s//%s, which is not installed; install it with: rpak update %s\n",
			id, mise.Extension, app.Version, app.Installation.Option())
		return 1
	case ok && !setsSwitch:
		if s := miseSwitch(app); s.Off() {
			from := "by default"
			if s.From != "" {
				from = "in " + tildeHome(s.From)
			}
			fmt.Fprintf(stderr, "rpak mise: mise is switched off for %s (%s=%s %s); switch it on with: rpak mise on %s\n",
				id, mise.SwitchVar, s.Value, from, id)
			return 1
		}
	}
	argv := append([]string{"run"}, options...)
	argv = append(argv, "--command=mise", id)
	return passthrough(append(argv, args[1:]...))
}

// miseList is "rpak mise" without an app: the apps that come with mise.
func miseList(options []string, stdout, stderr io.Writer) int {
	for _, o := range options {
		if !installationOption(o) {
			fmt.Fprintf(stderr, "rpak mise: unknown option %s\nSee \"rpak mise --help\".\n", o)
			return 2
		}
	}
	insts, _, err := installation.Env{}.Select(options, true)
	if err != nil {
		fmt.Fprintf(stderr, "rpak mise: %v\n", err)
		return 1
	}
	// The extension may be installed in another installation than the
	// apps listed.
	all := installation.Env{}.All()
	var apps []mise.App
	for _, a := range mise.Find(all) {
		for _, inst := range insts {
			if a.Installation.Path == inst.Path {
				apps = append(apps, a)
				break
			}
		}
	}
	if len(apps) == 0 {
		fmt.Fprintln(stdout, "No installed app comes with mise.")
		return 0
	}
	home, _ := os.UserHomeDir()
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "App\tmise\tTools\tSize")
	for _, a := range apps {
		id := a.ID
		if !a.Installation.User {
			id += " (" + strings.TrimPrefix(a.Installation.Option(), "--") + ")"
		}
		state := "on"
		switch s := miseSwitch(a); {
		case !a.ExtensionInstalled:
			state = "not installed"
		case s.Off():
			state = "off"
		}
		tools, size := "-", "-"
		if home != "" {
			dir := mise.DataDir(home, a.ID)
			var names []string
			for _, t := range mise.Tools(dir) {
				names = append(names, t.String())
			}
			if len(names) > 0 {
				tools = strings.Join(names, ", ")
			}
			if n := mise.Size(dir); n > 0 {
				size = humanSize(n)
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", id, state, tools, size)
	}
	_ = w.Flush()
	return 0
}

// miseSwitchCommand is "rpak mise on|off APP_ID...".
func miseSwitchCommand(state string, argv []string, stdout, stderr io.Writer) int {
	var options, ids []string
	for _, arg := range argv {
		switch {
		case arg == "-h" || arg == "--help":
			fmt.Fprint(stdout, miseUsage)
			return 0
		case installationOption(arg):
			options = append(options, arg)
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "rpak mise %s: unknown option %s\nSee \"rpak mise --help\".\n", state, arg)
			return 2
		default:
			ids = append(ids, arg)
		}
	}
	if len(ids) == 0 {
		fmt.Fprintf(stderr, "rpak mise %s: no app given\nSee \"rpak mise --help\".\n", state)
		return 2
	}
	if len(options) == 0 {
		options = []string{"--user"}
	}
	apps := miseApps()
	for _, id := range ids {
		if _, ok, installed := findMiseApp(apps, id); !ok {
			if installed {
				fmt.Fprintf(stderr, "rpak mise %s: %s does not come with mise\n", state, id)
			} else {
				fmt.Fprintf(stderr, "rpak mise %s: %s is not installed\n", state, id)
			}
			return 1
		}
	}
	flatpak := flatpakPath()
	code := 0
	for _, id := range ids {
		argv := append([]string{"override"}, options...)
		argv = append(argv, "--env="+mise.SwitchVar+"="+state, id)
		if os.Getenv("RPAK_DRY_RUN") == "1" {
			fmt.Fprintf(stderr, "rpak: dry run, would run: %s\n", shellQuote(append([]string{flatpak}, argv...)))
			continue
		}
		if c := runChild(flatpak, argv); c != 0 {
			code = c
			continue
		}
		fmt.Fprintf(stdout, "mise is %s for %s from its next start\n", state, id)
	}
	return code
}

// tildeHome writes a path under the home directory as ~/...
func tildeHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rel, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rel
	}
	return path
}
