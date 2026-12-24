package app

import (
	"os"
	"reflect"
	"testing"
)

func TestShellQuote(t *testing.T) {
	got := shellQuote([]string{"/usr/bin/flatpak", "install", "--subpath=/a b", "it's", "", "org.example.App//stable"})
	want := `/usr/bin/flatpak install '--subpath=/a b' 'it'\''s' '' org.example.App//stable`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestJobs(t *testing.T) {
	warned := 0
	warn := func(string, ...any) { warned++ }
	for v, want := range map[string]int{"": 4, "1": 1, "16": 16, "0": 4, "17": 4, "x": 4} {
		t.Setenv("RPAK_JOBS", v)
		if got := jobs(warn); got != want {
			t.Errorf("RPAK_JOBS=%q: got %d, want %d", v, got, want)
		}
	}
	if warned != 3 {
		t.Errorf("warned %d times, want 3", warned)
	}
}

func TestIsTerminal(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	// A character device, but not a terminal.
	if isTerminal(devNull) {
		t.Error("/dev/null is reported as a terminal")
	}
}

func TestRemotesArgv(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"remotes"}, []string{"remotes", "--show-disabled"}},
		{[]string{"-v", "remotes", "-d"}, []string{"-v", "remotes", "--show-disabled", "-d"}},
		{[]string{"remote-list", "--user"}, []string{"remote-list", "--show-disabled", "--user"}},
		{[]string{"remotes", "--show-disabled"}, []string{"remotes", "--show-disabled"}},
	} {
		i := 0
		for leadingGlobal(c.in[i]) {
			i++
		}
		if got := remotesArgv(c.in, i); !reflect.DeepEqual(got, c.want) {
			t.Errorf("remotesArgv(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
