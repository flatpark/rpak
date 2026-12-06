package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// miseEnv makes a home and a user installation with com.example.Editor,
// which comes with mise, and com.example.Plain, which does not.
func miseEnv(t *testing.T, extension bool) (home, user string) {
	t.Helper()
	home, user = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FLATPAK_USER_DIR", user)
	t.Setenv("FLATPAK_SYSTEM_DIR", t.TempDir())
	t.Setenv("FLATPAK_CONFIG_DIR", t.TempDir())
	t.Setenv("RPAK_DRY_RUN", "1")
	mk := func(path, text string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for id, meta := range map[string]string{
		"com.example.Editor": "[Application]\nname=com.example.Editor\n\n[Extension org.flatpark.Mise]\ndirectory=lib/flatpark-mise\nversion=1\n",
		"com.example.Plain":  "[Application]\nname=com.example.Plain\n",
	} {
		mk(filepath.Join(user, "app", id, "x86_64", "stable", "active", "metadata"), meta)
		if err := os.Symlink("x86_64/stable", filepath.Join(user, "app", id, "current")); err != nil {
			t.Fatal(err)
		}
	}
	if extension {
		mk(filepath.Join(user, "runtime", "org.flatpark.Mise", "x86_64", "1", "active", "metadata"), "[Runtime]\n")
	}
	mk(filepath.Join(home, ".var", "app", "com.example.Editor", "data", "mise", "installs", "uv", "0.13.13", "uv"), "x")
	return home, user
}

func runMise(argv ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = miseCommand(argv, &out, &errb)
	return code, out.String(), errb.String()
}

func TestMiseList(t *testing.T) {
	miseEnv(t, true)
	code, out, _ := runMise()
	if code != 0 || !strings.Contains(out, "com.example.Editor") || !strings.Contains(out, "uv@0.13.13") || strings.Contains(out, "Plain") {
		t.Errorf("%d %q", code, out)
	}
	if code, out, _ := runMise("--system"); code != 0 || !strings.Contains(out, "No installed app") {
		t.Errorf("--system: %d %q", code, out)
	}
	if code, _, _ := runMise("--branch=x"); code != 2 {
		t.Errorf("unknown option: %d", code)
	}
}

func TestMiseListExtensionMissing(t *testing.T) {
	miseEnv(t, false)
	if _, out, _ := runMise(); !strings.Contains(out, "not installed") {
		t.Errorf("%q", out)
	}
	if code, _, errs := runMise("com.example.Editor", "ls"); code != 1 || !strings.Contains(errs, "rpak update --user") {
		t.Errorf("%d %q", code, errs)
	}
}

func TestMiseRun(t *testing.T) {
	_, user := miseEnv(t, true)
	// The dry run prints the command passthrough would exec.
	r, w, _ := os.Pipe()
	stderr := os.Stderr
	os.Stderr = w
	code, _, _ := runMise("--user", "com.example.Editor", "use", "-g", "node@24")
	w.Close()
	os.Stderr = stderr
	var got bytes.Buffer
	_, _ = got.ReadFrom(r)
	if code != 0 || !strings.Contains(got.String(), "run --user --command=mise com.example.Editor use -g node@24") {
		t.Errorf("%d %q", code, got.String())
	}

	if code, _, errs := runMise("com.example.Plain", "ls"); code != 1 || !strings.Contains(errs, "does not come with mise") {
		t.Errorf("plain: %d %q", code, errs)
	}
	if code, _, _ := runMise("--command=sh", "com.example.Editor"); code != 2 {
		t.Errorf("--command: %d", code)
	}

	if err := os.MkdirAll(filepath.Join(user, "overrides"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(user, "overrides", "com.example.Editor"), []byte("[Environment]\nFLATPARK_MISE=off\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runMise("com.example.Editor", "ls"); code != 1 || !strings.Contains(errs, "rpak mise on com.example.Editor") {
		t.Errorf("off: %d %q", code, errs)
	}
	if _, out, _ := runMise(); !strings.Contains(out, " off ") {
		t.Errorf("list off: %q", out)
	}
}

func TestMiseOffByDefault(t *testing.T) {
	_, user := miseEnv(t, true)
	meta := filepath.Join(user, "app", "com.example.Editor", "x86_64", "stable", "active", "metadata")
	text, _ := os.ReadFile(meta)
	if err := os.WriteFile(meta, append(text, "\n[Environment]\nFLATPARK_MISE=off\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runMise("com.example.Editor", "ls"); code != 1 || !strings.Contains(errs, "off by default") {
		t.Errorf("%d %q", code, errs)
	}
	if _, out, _ := runMise(); !strings.Contains(out, " off ") {
		t.Errorf("list: %q", out)
	}
}

func TestMiseSwitch(t *testing.T) {
	miseEnv(t, true)
	if code, _, _ := runMise("off"); code != 2 {
		t.Errorf("no app: %d", code)
	}
	if code, _, errs := runMise("off", "com.example.Plain"); code != 1 || !strings.Contains(errs, "does not come with mise") {
		t.Errorf("plain: %d %q", code, errs)
	}
	if code, _, errs := runMise("on", "com.example.Missing"); code != 1 || !strings.Contains(errs, "not installed") {
		t.Errorf("missing: %d %q", code, errs)
	}
	if code, _, errs := runMise("off", "com.example.Editor"); code != 0 || !strings.Contains(errs, "override --user --env=FLATPARK_MISE=off com.example.Editor") {
		t.Errorf("%d %q", code, errs)
	}
	if code, _, errs := runMise("on", "--system", "com.example.Editor"); code != 0 || !strings.Contains(errs, "override --system --env=FLATPARK_MISE=on com.example.Editor") {
		t.Errorf("--system: %d %q", code, errs)
	}
}

func TestCompleteMise(t *testing.T) {
	miseEnv(t, true)
	for line, want := range map[string]string{
		"rpak mise ":                        "on \noff \ncom.example.Editor \n",
		"rpak mise com.":                    "com.example.Editor \n",
		"rpak mise off ":                    "com.example.Editor \n",
		"rpak mise off com.example.Editor ": "",
		"rpak mise com.example.Editor ":     "",
		"rpak mise --u":                     "--user \n",
	} {
		cur := line[strings.LastIndexByte(line, ' ')+1:]
		var out bytes.Buffer
		completeCommand([]string{line, strconv.Itoa(len(line)), cur}, &out)
		if out.String() != want {
			t.Errorf("%q: got %q, want %q", line, out.String(), want)
		}
	}
}
