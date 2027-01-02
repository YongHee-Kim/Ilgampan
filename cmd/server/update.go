package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The release workflow sets version with -ldflags "-X main.version=v1.2.3". A
// build without one is somebody's own, and is never replaced.
//
// releasesURL can only be changed in the same way, for a trial of an update. It
// isn't an option, because whoever sets it chooses the program that runs next.
var (
	version     = devVersion
	releasesURL = "https://api.github.com/repos/YongHee-Kim/Ilgampan/releases/latest"
)

const (
	devVersion = "dev"
	// The names of the files in a release.
	exeAsset  = "Ilgampan.exe"
	sumsAsset = "SHA256SUMS.txt"

	maxProgramBytes = 500 << 20
	startLimit      = 30 * time.Second // For a new version to answer
)

// updateStatus is the answer of every /api/update route.
type updateStatus struct {
	Version   string `json:"version"`
	CanUpdate bool   `json:"can_update"` // False for a build of one's own
	// These are empty until a check finds a release.
	Latest    string `json:"latest"`
	NotesURL  string `json:"notes_url"`
	Available bool   `json:"available"` // Latest is newer than Version

	State      string `json:"state"` // "idle", "downloading", "restarting" or "error"
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Error      string `json:"error"`
}

// updater replaces this program with a newer release, only when asked to.
type updater struct {
	exe     string // The program's own path
	client  *http.Client
	restart func() // Ends this copy. main then starts the new one

	// versionOf runs a program and returns what it calls itself.
	versionOf func(ctx context.Context, exe string) (string, error)

	mu              sync.Mutex
	status          updateStatus
	exeURL, sumsURL string // Of status.Latest
}

func newUpdater(restart func()) *updater {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("Finding the program's own file: %v", err)
	}
	return &updater{
		exe:       exe,
		restart:   restart,
		client:    &http.Client{CheckRedirect: onlyHTTPS},
		versionOf: askVersion,
		status:    updateStatus{Version: version, CanUpdate: version != devVersion && exe != "", State: "idle"},
	}
}

func onlyHTTPS(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	return checkURL(req.URL.String())
}

// checkURL refuses addresses that somebody on the network could answer for.
func checkURL(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	if u.Scheme != "https" && !strings.HasPrefix(releasesURL, "http://127.0.0.1:") {
		return fmt.Errorf("%s isn't a safe address", address)
	}
	return nil
}

func (u *updater) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		writeSettingsJSON(w, http.StatusOK, u.snapshot())
	})
	mux.HandleFunc("POST /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		if err := u.check(r.Context()); err != nil {
			log.Printf("Checking for updates: %v", err)
			writeSettingsError(w, http.StatusBadGateway, "Can't check for updates. Check the internet connection, and try again later.")
			return
		}
		writeSettingsJSON(w, http.StatusOK, u.snapshot())
	})
	mux.HandleFunc("POST /api/update/install", func(w http.ResponseWriter, r *http.Request) {
		if err := u.start(); err != nil {
			writeSettingsError(w, http.StatusConflict, err.Error())
			return
		}
		writeSettingsJSON(w, http.StatusAccepted, u.snapshot())
	})
}

func (u *updater) snapshot() updateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

func (u *updater) change(f func(*updateStatus)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	f(&u.status)
}

// check asks GitHub for the latest release. That a project has none isn't an
// error.
func (u *updater) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := u.get(ctx, releasesURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var release struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&release); err != nil {
		return err
	}
	if _, ok := parseVersion(release.TagName); !ok {
		return fmt.Errorf("the latest release is called %q, which isn't a version", release.TagName)
	}
	files := map[string]string{}
	for _, a := range release.Assets {
		files[a.Name] = a.URL
	}
	if files[exeAsset] == "" || files[sumsAsset] == "" {
		return fmt.Errorf("release %s doesn't have %s and %s", release.TagName, exeAsset, sumsAsset)
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy() {
		return nil // An install goes on with the release it started with.
	}
	u.exeURL, u.sumsURL = files[exeAsset], files[sumsAsset]
	u.status.Latest, u.status.NotesURL = release.TagName, release.HTMLURL
	u.status.Available = newer(release.TagName, u.status.Version)
	return nil
}

// busy needs the lock.
func (u *updater) busy() bool {
	return u.status.State == "downloading" || u.status.State == "restarting"
}

// start installs the release that the last check found, in the background.
func (u *updater) start() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case !u.status.CanUpdate:
		return errors.New("This copy was built on this PC, so it isn't replaced. Get the new code and build it again.")
	case u.busy():
		return errors.New("An update is already running.")
	case !u.status.Available:
		return errors.New("There is no newer version. Check for updates first.")
	}
	u.status.State, u.status.Error, u.status.Downloaded, u.status.Total = "downloading", "", 0, 0
	want, exeURL, sumsURL := u.status.Latest, u.exeURL, u.sumsURL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if err := u.install(ctx, want, exeURL, sumsURL); err != nil {
			log.Printf("Updating to %s: %v", want, err)
			u.change(func(s *updateStatus) {
				s.State, s.Error = "error", "The update failed, and nothing was changed: "+err.Error()
			})
			return
		}
		log.Printf("Updated to %s. Restarting...", want)
		u.change(func(s *updateStatus) { s.State = "restarting" })
		pending.Store(&newVersion{exe: u.exe, version: want})
		u.restart()
	}()
	return nil
}

// The program's old and new file are beside it, so that renaming is enough.
func oldFile(exe string) string { return strings.TrimSuffix(exe, ".exe") + ".old.exe" }
func newFile(exe string) string { return strings.TrimSuffix(exe, ".exe") + ".new.exe" }

// install downloads the program, checks it, and puts it in place of this one,
// which goes on running from its new name.
func (u *updater) install(ctx context.Context, want, exeURL, sumsURL string) error {
	sum, err := u.expectedSum(ctx, sumsURL)
	if err != nil {
		return err
	}
	next := newFile(u.exe)
	defer os.Remove(next) // It is gone already if all went well.
	got, err := u.download(ctx, exeURL, next)
	if err != nil {
		return err
	}
	if got != sum {
		return errors.New("the downloaded file is damaged or isn't the released one")
	}
	if v, err := u.versionOf(ctx, next); err != nil {
		return fmt.Errorf("the new program doesn't start: %w", err)
	} else if v != want {
		return fmt.Errorf("the new program is version %q instead of %q", v, want)
	}
	return swap(u.exe)
}

// swap renames exe to its old name, and the new file to exe. Windows allows that
// for a running program, but not to overwrite it.
func swap(exe string) error {
	if err := os.Remove(oldFile(exe)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the version before this one: %w", err)
	}
	if err := rename(exe, oldFile(exe)); err != nil {
		return err
	}
	if err := rename(newFile(exe), exe); err != nil {
		return errors.Join(err, rename(oldFile(exe), exe))
	}
	return nil
}

// rename tries for a while, because a virus scanner may have the file open.
func rename(from, to string) (err error) {
	for range 10 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

func (u *updater) get(ctx context.Context, address string) (*http.Response, error) {
	if err := checkURL(address); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Ilgampan")
	return u.client.Do(req)
}

// expectedSum reads the line for the program, as sha256sum writes it.
func (u *updater) expectedSum(ctx context.Context, address string) (string, error) {
	resp, err := u.get(ctx, address)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downloading %s: %s", sumsAsset, resp.Status)
	}
	lines := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for lines.Scan() {
		sum, name, _ := strings.Cut(strings.TrimSpace(lines.Text()), " ")
		if strings.TrimLeft(name, " *") == exeAsset && len(sum) == sha256.Size*2 {
			return strings.ToLower(sum), nil
		}
	}
	return "", errors.Join(fmt.Errorf("%s has no line for %s", sumsAsset, exeAsset), lines.Err())
}

// download saves a file and returns its SHA-256.
func (u *updater) download(ctx context.Context, address, path string) (string, error) {
	resp, err := u.get(ctx, address)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downloading %s: %s", exeAsset, resp.Status)
	}
	u.change(func(s *updateStatus) { s.Total = max(resp.ContentLength, 0) })
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	progress := writerFunc(func(p []byte) (int, error) {
		u.change(func(s *updateStatus) { s.Downloaded += int64(len(p)) })
		return len(p), nil
	})
	n, err := io.Copy(io.MultiWriter(f, hash, progress), io.LimitReader(resp.Body, maxProgramBytes+1))
	if err != nil {
		return "", err
	}
	if n > maxProgramBytes {
		return "", errors.New("the file is too large")
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func askVersion(ctx context.Context, exe string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--version")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	return string(bytes.TrimSpace(out)), err
}

var versionPattern = regexp.MustCompile(`^v(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})$`)

// parseVersion accepts only plain versions such as v1.2.3.
func parseVersion(s string) (v [3]int, ok bool) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return v, false
	}
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func newer(a, b string) bool {
	x, okX := parseVersion(a)
	y, okY := parseVersion(b)
	if !okX || !okY {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// newVersion is an installed update.
type newVersion struct{ exe, version string }

// pending is what main starts once this copy has closed the board.
var pending atomic.Pointer[newVersion]

// startNewVersion starts the program that now has this one's name, with the same
// options. If it ends before it answers, the old one comes back.
func startNewVersion(next newVersion, port int) error {
	exe, want := next.exe, next.version
	cmd, err := launch(exe)
	if err == nil {
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		limit := time.After(startLimit)
		for {
			select {
			case err = <-exited:
				err = fmt.Errorf("version %s ended at once: %v", want, err)
			case <-limit:
				return nil // It is still running, perhaps upgrading a large database.
			case <-time.After(300 * time.Millisecond):
				if runningVersion(port) == want {
					return nil
				}
				continue
			}
			break
		}
	}
	log.Printf("Going back to %s, because %v", version, err)
	if err := errors.Join(rename(exe, newFile(exe)), rename(oldFile(exe), exe)); err != nil {
		return err
	}
	os.Remove(newFile(exe))
	_, err = launch(exe)
	return err
}

func launch(exe string) (*exec.Cmd, error) {
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd, cmd.Start()
}

// runningVersion asks the board on a port for its version.
func runningVersion(port int) string {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/update", port))
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var s updateStatus
	json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&s)
	return s.Version
}

// removeOldVersion deletes what an update left behind. The version before this
// one may still be running for a moment.
func removeOldVersion() {
	exe, err := os.Executable()
	if err != nil || version == devVersion {
		return
	}
	for range 60 {
		if err := os.Remove(oldFile(exe)); err == nil || errors.Is(err, fs.ErrNotExist) {
			return
		}
		time.Sleep(time.Second)
	}
}
