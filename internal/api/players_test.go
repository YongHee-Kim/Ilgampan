package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const akboJSON = `{"api": 1, "name": "Akbo", "version": "akbo_core 0.1.0", "extensions": [".akbo", ".mid"], "entry": "player.js"}`

// install writes the files of a player, given as pairs of name and content.
func (e *env) install(folder string, files ...string) {
	e.t.Helper()
	for i := 0; i < len(files); i += 2 {
		name := filepath.Join(e.players, folder, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			e.t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(files[i+1]), 0o644); err != nil {
			e.t.Fatal(err)
		}
	}
}

func TestPlayersCanBeInstalledWhileTheBoardRuns(t *testing.T) {
	e := newEnv(t, testLimit)
	if r := e.get("/api/players"); r.status != 200 || strings.TrimSpace(string(r.body)) != "[]" {
		t.Errorf("without players: %d %s", r.status, r.body)
	}
	e.install("akbo", "player.json", akboJSON, "player.js", "export {}", "akbo.wasm", "\x00asm", "more/worker.js", "1")
	e.install(".akbo-new", "player.json", akboJSON, "player.js", "half")

	var got []webPlayer
	e.get("/api/players").into(200, &got)
	if len(got) != 1 || got[0].Folder != "akbo" || got[0].Name != "Akbo" || got[0].Version != "akbo_core 0.1.0" ||
		strings.Join(got[0].Extensions, " ") != ".akbo .mid" || got[0].EntryURL != "/players/akbo/player.js" {
		t.Errorf("got %+v", got)
	}
	for path, want := range map[string]string{
		"/players/akbo/player.js":      "text/javascript; charset=utf-8",
		"/players/akbo/akbo.wasm":      "application/wasm", // The browser compiles nothing else while it loads.
		"/players/akbo/more/worker.js": "text/javascript; charset=utf-8",
		"/players/akbo/player.json":    "application/json",
	} {
		r := e.get(path)
		if r.status != 200 || r.header.Get("Content-Type") != want {
			t.Errorf("%s: %d %q", path, r.status, r.header.Get("Content-Type"))
		}
		// A player may be replaced, so the browser has to ask each time. Its worker follows the policy sent with it.
		if r.header.Get("Cache-Control") != "no-cache" || !strings.Contains(r.header.Get("Content-Security-Policy"), "'wasm-unsafe-eval'") {
			t.Errorf("%s: headers %v", path, r.header)
		}
	}
}

func TestPlayersServeNothingElse(t *testing.T) {
	e := newEnv(t, testLimit)
	e.install("akbo", "player.json", akboJSON, "player.js", "export {}")
	e.install(".akbo-new", "player.js", "half")
	e.install("", "secret.txt", "TOP SECRET")
	for _, path := range []string{
		"/players", "/players/", "/players/akbo", "/players/akbo/", "/players/akbo/gone.js", "/players/gone/player.js",
		"/players/secret.txt", "/players/.akbo-new/player.js", "/players/akbo/..%2f..%2fboard.db", "/players/akbo/..%5c..%5cboard.db",
		"/players/%2e%2e/board.db", "/players/..%2fboard.db", "/players/akbo/%2e%2e/secret.txt", "/players/akbo/C:%5cWindows%5cwin.ini",
	} {
		if r := e.get(path); r.status < 300 || strings.Contains(string(r.body), "SECRET") || strings.Contains(string(r.body), "SQLite") {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	outside := filepath.Join(filepath.Dir(e.players), "outside.js")
	if err := os.WriteFile(outside, []byte("TOP SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(e.players, "akbo", "link.js")); err != nil {
		t.Logf("no links on this PC: %v", err)
	} else if r := e.get("/players/akbo/link.js"); r.status < 400 {
		t.Errorf("a link leaves the folder: %d %s", r.status, r.body)
	}
}

func TestPlayersWithMistakesAreLeftOut(t *testing.T) {
	change := func(key string, value any) string {
		var about map[string]any
		if err := json.Unmarshal([]byte(akboJSON), &about); err != nil {
			t.Fatal(err)
		}
		about[key] = value
		text, err := json.Marshal(about)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	for says, text := range map[string]string{
		"api is 2":                 change("api", 2),
		"name is missing":          change("name", ""),
		"extensions is missing":    change("extensions", []string{}),
		`extension ".MID"`:         change("extensions", []string{".MID"}),
		`extension "mid"`:          change("extensions", []string{"mid"}),
		`entry is ""`:              change("entry", ""),
		`entry is "../player.js"`:  change("entry", "../player.js"),
		`entry is "//evil.com/js"`: change("entry", "//evil.com/js"),
		"invalid character":        "nonsense",
	} {
		e := newEnv(t, testLimit)
		e.install("akbo", "player.json", text)
		e.install("good", "player.json", akboJSON)
		e.install("Not Good", "player.json", akboJSON)
		e.install("empty", "player.js", "")
		players, problems := readPlayers(e.players)
		if len(players) != 1 || players[0].Folder != "good" || len(problems) != 3 {
			t.Errorf("%s: %+v, %v", says, players, problems)
			continue
		}
		found := false
		for _, p := range problems {
			found = found || strings.Contains(p.Error(), says)
		}
		if !found {
			t.Errorf("%q isn't in %v", says, problems)
		}
	}
	e := newEnv(t, testLimit)
	e.install("akbo", "player.json", "nonsense")
	if r := e.get("/api/players"); r.status != http.StatusOK {
		t.Errorf("one broken player: %d", r.status)
	}
}
