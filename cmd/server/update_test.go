package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v1.0.1", "v1.0.0", true}, {"v1.10.0", "v1.9.9", true}, {"v2.0.0", "v1.9.9", true},
		{"v1.0.0", "v1.0.0", false}, {"v1.0.0", "v1.0.1", false}, {"v0.9.9", "v1.0.0", false},
		{"v1.1.0", "dev", false}, {"1.1.0", "v1.0.0", false}, {"v1.1.0-beta", "v1.0.0", false}, {"", "", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// fakeRelease is a GitHub with one release.
type fakeRelease struct {
	tag, program, sums string
	missing            bool
}

// testUpdater has an installed program v1.0.0 whose file contains "old".
func testUpdater(t *testing.T, r *fakeRelease) *updater {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		base := "http://" + req.Host
		switch req.URL.Path {
		case "/latest":
			if r.tag == "" {
				http.NotFound(w, req)
				return
			}
			assets := []map[string]string{{"name": exeAsset, "browser_download_url": base + "/exe"}}
			if !r.missing {
				assets = append(assets, map[string]string{"name": sumsAsset, "browser_download_url": base + "/sums"})
			}
			json.NewEncoder(w).Encode(map[string]any{"tag_name": r.tag, "html_url": "https://github.com/notes", "assets": assets})
		case "/exe":
			fmt.Fprint(w, r.program)
		case "/sums":
			fmt.Fprint(w, r.sums)
		}
	}))
	t.Cleanup(srv.Close)
	before := releasesURL
	releasesURL = srv.URL + "/latest"
	t.Cleanup(func() { releasesURL = before })

	exe := filepath.Join(t.TempDir(), "Ilgampan.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &updater{
		exe: exe, client: srv.Client(), restart: func() {},
		versionOf: func(_ context.Context, exe string) (string, error) {
			b, err := os.ReadFile(exe)
			return strings.TrimPrefix(string(b), "program "), err
		},
		status: updateStatus{Version: "v1.0.0", CanUpdate: true, State: "idle"},
	}
}

func sumLine(program string) string {
	return fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(program)), exeAsset)
}

func (u *updater) wait(t *testing.T) updateStatus {
	t.Helper()
	for range 500 {
		if s := u.snapshot(); s.State != "downloading" {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the update didn't end")
	return updateStatus{}
}

func content(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "no file"
	}
	return string(b)
}

func TestUpdate(t *testing.T) {
	t.Cleanup(func() { pending.Store(nil) })
	const program = "program v1.1.0"
	u := testUpdater(t, &fakeRelease{tag: "v1.1.0", program: program, sums: "00  other.txt\n" + sumLine(program)})
	restarted := make(chan bool, 1)
	u.restart = func() { restarted <- true }
	// The version before this one may have left its file.
	os.WriteFile(oldFile(u.exe), []byte("older"), 0o644)

	if err := u.start(); err == nil {
		t.Fatal("installed without a check")
	}
	if err := u.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := u.snapshot(); !s.Available || s.Latest != "v1.1.0" || s.NotesURL == "" {
		t.Fatalf("after the check: %+v", s)
	}
	if err := u.start(); err != nil {
		t.Fatal(err)
	}
	if s := u.wait(t); s.State != "restarting" || s.Downloaded != int64(len(program)) {
		t.Fatalf("after the update: %+v", s)
	}
	<-restarted
	if content(u.exe) != program || content(oldFile(u.exe)) != "old" || content(newFile(u.exe)) != "no file" {
		t.Errorf("files: %q, %q, %q", content(u.exe), content(oldFile(u.exe)), content(newFile(u.exe)))
	}
	if next := pending.Load(); next == nil || *next != (newVersion{u.exe, "v1.1.0"}) {
		t.Errorf("pending: %+v", next)
	}
	if err := u.start(); err == nil {
		t.Error("a second update started")
	}
}

func TestRefusedUpdates(t *testing.T) {
	const good = "program v1.1.0"
	for name, r := range map[string]fakeRelease{
		"another file than the sums say": {program: good + "x", sums: sumLine(good)},
		"no line for the program":        {program: good, sums: "abc  other.exe\n"},
		"another version than it says":   {program: "program v1.0.9", sums: sumLine("program v1.0.9")},
	} {
		t.Run(name, func(t *testing.T) {
			r.tag = "v1.1.0"
			u := testUpdater(t, &r)
			u.restart = func() { t.Error("restarted") }
			if err := u.check(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := u.start(); err != nil {
				t.Fatal(err)
			}
			if s := u.wait(t); s.State != "error" || s.Error == "" {
				t.Errorf("status: %+v", s)
			}
			if content(u.exe) != "old" || content(newFile(u.exe)) != "no file" || pending.Load() != nil {
				t.Errorf("the program changed: %q, %q", content(u.exe), content(newFile(u.exe)))
			}
		})
	}
}

func TestChecksThatFindNothing(t *testing.T) {
	for name, c := range map[string]struct {
		r    fakeRelease
		fail bool
	}{
		"no release":       {r: fakeRelease{}},
		"the same version": {r: fakeRelease{tag: "v1.0.0"}},
		"an older version": {r: fakeRelease{tag: "v0.9.0"}},
		"not a version":    {r: fakeRelease{tag: "nightly"}, fail: true},
		"a missing file":   {r: fakeRelease{tag: "v1.1.0", missing: true}, fail: true},
	} {
		t.Run(name, func(t *testing.T) {
			u := testUpdater(t, &c.r)
			if err := u.check(t.Context()); (err != nil) != c.fail {
				t.Errorf("check: %v", err)
			}
			if u.snapshot().Available || u.start() == nil {
				t.Errorf("offered: %+v", u.snapshot())
			}
		})
	}
}

func TestOwnBuildsAreNeverReplaced(t *testing.T) {
	u := testUpdater(t, &fakeRelease{tag: "v9.0.0"})
	u.status.Version, u.status.CanUpdate = devVersion, newUpdater(nil).status.CanUpdate
	if err := u.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := u.start(); err == nil || !strings.Contains(err.Error(), "built on this PC") {
		t.Errorf("start: %v", err)
	}
}

func TestUpdatesNeedHTTPS(t *testing.T) {
	if checkURL("http://github.com/x") == nil || checkURL("file:///C:/x.exe") == nil || checkURL("https://github.com/x") != nil {
		t.Error("only https is safe")
	}
}
