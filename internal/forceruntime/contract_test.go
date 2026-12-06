package forceruntime

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/flatpark/rpak/internal/extradata"
	"github.com/flatpark/rpak/patches"
)

// The public package patches reads what Save and SaveExtra write: the
// contract other programs (Parkland) rely on.
func TestPatchesPackageReadsSavedFile(t *testing.T) {
	dir := t.TempDir()
	rec := Record{Ref: "app/a.A/x86_64/stable", Target: "26.08", Remote: "flathub", Method: MethodReexport,
		Original: "org.freedesktop.Platform/x86_64/25.08", Runtime: "org.freedesktop.Platform/x86_64/26.08", Upstream: "c1"}
	plain := Record{Ref: "app/b.B/x86_64/stable", Remote: "flathub", Method: MethodPatch,
		Original: "org.gnome.Platform/x86_64/48", Runtime: "org.gnome.Platform/x86_64/49"}
	if err := Save(dir, []Record{rec, plain}); err != nil {
		t.Fatal(err)
	}
	src := extradata.Replacement{Name: "app.deb", File: extradata.File{URL: "https://new/app.deb", SHA256: "aa", Size: 2},
		Base: extradata.File{URL: "https://old/app.deb", SHA256: "bb", Size: 1}}
	if err := SaveExtra(dir, []ExtraRecord{{Ref: rec.Ref, Remote: "flathub", Upstream: "c1", Sources: []extradata.Replacement{src}}}); err != nil {
		t.Fatal(err)
	}
	if RecordsPath(dir) != patches.Path(dir) {
		t.Fatalf("RecordsPath %s, patches.Path %s", RecordsPath(dir), patches.Path(dir))
	}
	got, err := patches.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []patches.App{
		{Ref: rec.Ref,
			ForceRuntime: &patches.ForceRuntime{Target: "26.08", Remote: "flathub", Method: patches.MethodReexport,
				Original: rec.Original, Runtime: rec.Runtime, Upstream: "c1"},
			ExtraData: &patches.ExtraData{Remote: "flathub", Upstream: "c1", Sources: []patches.Source{{Name: "app.deb",
				File: patches.File{URL: "https://new/app.deb", SHA256: "aa", Size: 2},
				Base: patches.File{URL: "https://old/app.deb", SHA256: "bb", Size: 1}}}}},
		{Ref: plain.Ref,
			ForceRuntime: &patches.ForceRuntime{Remote: "flathub", Method: patches.MethodPatch,
				Original: plain.Original, Runtime: plain.Runtime}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("patches.Load:\n got %+v\nwant %+v", got, want)
	}
	if MethodPatch != patches.MethodPatch || MethodReexport != patches.MethodReexport || RemoteName != patches.LocalRemote ||
		Kind != patches.KindForceRuntime || ExtraKind != patches.KindExtraData {
		t.Fatal("constants differ from package patches")
	}
}

// Kinds patches does not know are listed, not an error; a missing file
// has no patches.
func TestPatchesPackageOtherKinds(t *testing.T) {
	dir := t.TempDir()
	if got, err := patches.Load(dir); err != nil || got != nil {
		t.Fatalf("missing file: %v, %v", got, err)
	}
	path := patches.Path(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := `{"version":1,"apps":{"app/c.C/x86_64/stable":{"future":{"x":1}}}}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := patches.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID() != "c.C" || !reflect.DeepEqual(got[0].Other, []string{"future"}) {
		t.Fatalf("got %+v", got)
	}
	if err := os.WriteFile(path, []byte(`{"version":2,"apps":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := patches.Load(dir); err == nil {
		t.Fatal("version 2: no error")
	}
}
