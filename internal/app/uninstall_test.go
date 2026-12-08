package app

import (
	"slices"
	"testing"
)

func TestUninstallPlan(t *testing.T) {
	for _, c := range []struct {
		argv     []string
		i        int
		terminal bool
		sudo     bool
		want     []string // nil: argv unchanged
		ids      []string
	}{
		// a question: --delete-data added on a terminal
		{[]string{"uninstall", "com.example.One"}, 0, true, false, []string{"uninstall", "--delete-data", "com.example.One"}, nil},
		{[]string{"-v", "uninstall", "--user", "a.B", "c.D"}, 1, true, false, []string{"-v", "uninstall", "--delete-data", "--user", "a.B", "c.D"}, nil},
		{[]string{"uninstall", "--arch", "x86_64", "a.B"}, 0, true, false, []string{"uninstall", "--delete-data", "--arch", "x86_64", "a.B"}, nil},
		{[]string{"uninstall", "a.B", "runtime/org.x.Platform/x86_64/1"}, 0, true, false, []string{"uninstall", "--delete-data", "a.B", "runtime/org.x.Platform/x86_64/1"}, nil},
		{[]string{"uninstall", "strata"}, 0, true, false, []string{"uninstall", "--delete-data", "strata"}, nil},
		{[]string{"uninstall", "a.B", "strata", "beta"}, 0, true, false, []string{"uninstall", "--delete-data", "a.B", "strata", "beta"}, nil},
		// an answer: --delete-data taken out, rpak deletes
		{[]string{"uninstall", "--delete-data", "a.B"}, 0, true, false, []string{"uninstall", "a.B"}, []string{"a.B"}},
		{[]string{"uninstall", "a.B", "--delete-data"}, 0, false, false, []string{"uninstall", "a.B"}, []string{"a.B"}},
		{[]string{"uninstall", "--delete-data", "app/a.B/x86_64/stable", "c.D//beta", "a.B", "runtime/org.x.Platform/x86_64/1"}, 0, true, false,
			[]string{"uninstall", "app/a.B/x86_64/stable", "c.D//beta", "a.B", "runtime/org.x.Platform/x86_64/1"}, []string{"a.B", "c.D"}},
		{[]string{"uninstall", "--delete-data", "a.B", "stable"}, 0, true, false, []string{"uninstall", "a.B", "stable"}, []string{"a.B"}},
		{[]string{"uninstall", "--delete-data", "--", "a.B", "--delete-data"}, 0, true, false, []string{"uninstall", "--", "a.B", "--delete-data"}, []string{"a.B"}},
		// unchanged
		{[]string{"uninstall", "--delete-data", "strata"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--delete-data", "a.B", "strata", "c.D"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--delete-data", "a.B", "beta"}, 0, true, false, []string{"uninstall", "a.B", "beta"}, []string{"a.B"}},
		{[]string{"uninstall", "strata"}, 0, false, false, nil, nil},
		{[]string{"uninstall", "a.B"}, 0, false, false, nil, nil},
		{[]string{"uninstall", "a.B"}, 0, true, true, nil, nil},
		{[]string{"uninstall", "--delete-data", "a.B"}, 0, true, true, nil, nil},
		{[]string{"uninstall", "-y", "a.B"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "-uy", "--delete-data", "a.B"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--assumeyes", "a.B"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--noninteractive", "a.B"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--all"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--unused", "--delete-data"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--delete-data"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--runtime", "org.x.Platform"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--runtime", "--delete-data", "org.x.Platform"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "runtime/org.x.Platform/x86_64/1"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--help"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "-h", "--delete-data", "a.B"}, 0, true, false, nil, nil},
		{[]string{"uninstall"}, 0, true, false, nil, nil},
		{[]string{"uninstall", "--arch", "x86_64"}, 0, true, false, nil, nil},
	} {
		want := c.want
		if want == nil {
			want = c.argv
		}
		got, ids := uninstallPlan(c.argv, c.i, c.terminal, c.sudo)
		if !slices.Equal(got, want) || !slices.Equal(ids, c.ids) {
			t.Errorf("%q (terminal %v, sudo %v): %q %q, want %q %q", c.argv, c.terminal, c.sudo, got, ids, want, c.ids)
		}
	}
}
