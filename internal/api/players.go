package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// playerAPI is the version of docs/web-player-contract.md that the page can use.
const playerAPI = 1

var (
	playerFolder    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	playerFile      = regexp.MustCompile(`^[A-Za-z0-9_-]+\.m?js$`)
	playerExtension = regexp.MustCompile(`^\.[a-z0-9]+$`)
)

type webPlayer struct {
	Folder     string   `json:"folder"`
	Name       string   `json:"name"`
	Version    string   `json:"version"`
	Extensions []string `json:"extensions"`
	EntryURL   string   `json:"entry_url"`
}

// PlayerRoutes returns the routes function for [New] that serves the web players
// in the folder "players" of the data folder. They are read at each request, so a
// player can be installed or replaced while the board runs. Players are part of
// the page and can do all that the user can: only the user puts them there.
func PlayerRoutes(dataDir string) func(*http.ServeMux) {
	dir := filepath.Join(dataDir, "players")
	players, problems := readPlayers(dir)
	for _, p := range players {
		log.Printf("Web player:   %s, %s", p.Name, p.Version)
	}
	for _, err := range problems { // Only at the start, as pages ask for the list often.
		log.Printf("Web player left out: %v", err)
	}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /api/players", answer(http.StatusOK, func(*http.Request) (any, error) {
			players, _ := readPlayers(dir)
			return players, nil
		}))
		mux.HandleFunc("GET /players/{folder}/{file...}", func(w http.ResponseWriter, r *http.Request) {
			servePlayer(w, r, dir, r.PathValue("folder"), r.PathValue("file"))
		})
	}
}

// readPlayers lists the players in dir, by folder, and says what is wrong with
// the folders that hold none.
func readPlayers(dir string) ([]webPlayer, []error) {
	players := []webPlayer{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return players, nil
	} else if err != nil {
		return players, []error{err}
	}
	var problems []error
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !e.IsDir() { // Such as a copy that isn't finished
			continue
		}
		p, err := readPlayer(dir, e.Name())
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", filepath.Join(dir, e.Name()), err))
			continue
		}
		players = append(players, p)
	}
	return players, problems
}

func readPlayer(dir, folder string) (webPlayer, error) {
	var about struct {
		API        int      `json:"api"`
		Name       string   `json:"name"`
		Version    string   `json:"version"`
		Extensions []string `json:"extensions"`
		Entry      string   `json:"entry"`
	}
	if !playerFolder.MatchString(folder) {
		return webPlayer{}, errors.New("the folder's name may only have a-z, 0-9, - and _")
	}
	text, err := os.ReadFile(filepath.Join(dir, folder, "player.json"))
	if err != nil {
		return webPlayer{}, err
	}
	if err := json.Unmarshal(text, &about); err != nil {
		return webPlayer{}, fmt.Errorf("player.json: %w", err)
	}
	switch {
	case about.API != playerAPI:
		return webPlayer{}, fmt.Errorf("player.json: api is %d, but this board needs %d", about.API, playerAPI)
	case about.Name == "":
		return webPlayer{}, errors.New("player.json: name is missing")
	case len(about.Extensions) == 0:
		return webPlayer{}, errors.New("player.json: extensions is missing")
	case !playerFile.MatchString(about.Entry):
		return webPlayer{}, fmt.Errorf("player.json: entry is %q, not the name of a .js file", about.Entry)
	}
	for _, ext := range about.Extensions {
		if !playerExtension.MatchString(ext) {
			return webPlayer{}, fmt.Errorf("player.json: the extension %q isn't lowercase with a dot", ext)
		}
	}
	return webPlayer{folder, about.Name, about.Version, about.Extensions, "/players/" + folder + "/" + about.Entry}, nil
}

func servePlayer(w http.ResponseWriter, r *http.Request, dir, folder, file string) {
	err := error(fs.ErrNotExist)
	if playerFolder.MatchString(folder) && fs.ValidPath(file) {
		// A root can't be left, not even through a link.
		var root *os.Root
		if root, err = os.OpenRoot(dir); err == nil {
			defer root.Close()
			err = serveFile(w, r, root.FS(), folder+"/"+file)
		}
	}
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, "Nothing here: "+r.Method+" "+r.URL.Path)
	default:
		log.Printf("serving %s: %v", r.URL.Path, err)
		writeError(w, http.StatusInternalServerError, "Internal error")
	}
}
