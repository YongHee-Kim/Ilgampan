package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"ilgampan/internal/board"
)

// appConfig is stored in %LOCALAPPDATA%\Ilgampan\settings.json.
type appConfig struct {
	DataDir         string `json:"data_dir,omitempty"`
	BackupDir       string `json:"backup_dir,omitempty"`
	AutoBackup      bool   `json:"auto_backup,omitempty"`
	BackupRetention int    `json:"backup_retention,omitempty"`
	LastBackupAt    string `json:"last_backup_at,omitempty"`
	LastBackupPath  string `json:"last_backup_path,omitempty"`
}

func defaultDataDir() (string, error) {
	if local := os.Getenv("LOCALAPPDATA"); local != "" && filepath.IsAbs(local) {
		return filepath.Join(filepath.Clean(local), "Ilgampan"), nil
	}
	if cache, err := os.UserCacheDir(); err == nil && cache != "" {
		return filepath.Join(filepath.Clean(cache), "Ilgampan"), nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("finding the default data folder: %w", err)
	}
	return filepath.Join(filepath.Dir(exe), "data"), nil
}

func configPath() (string, error) {
	dir, err := defaultDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

func loadConfig() (appConfig, error) {
	p, err := configPath()
	if err != nil {
		return appConfig{}, err
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return appConfig{}, nil
	}
	if err != nil {
		return appConfig{}, err
	}
	var cfg appConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return appConfig{}, err
	}
	return cfg, nil
}

func saveConfig(cfg appConfig) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if cfg == (appConfig{}) {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(raw, '\n'), 0o644)
}

type fileTypeStat struct {
	Count int   `json:"count"`
	Bytes int64 `json:"bytes"`
}

type storageStats struct {
	DBBytes      int64                   `json:"db_bytes"`
	MediaBytes   int64                   `json:"media_bytes"`
	OrphansBytes int64                   `json:"orphans_bytes"`
	WebviewBytes int64                   `json:"webview_bytes"`
	TotalBytes   int64                   `json:"total_bytes"`
	TotalFiles   int                     `json:"total_files"`
	ProjectCount int                     `json:"project_count"`
	IssueCount   int                     `json:"issue_count"`
	ByType       map[string]fileTypeStat `json:"by_type"`
}

type settingsResponse struct {
	DataDir           string       `json:"data_dir"`
	DefaultDataDir    string       `json:"default_data_dir"`
	ConfiguredDataDir string       `json:"configured_data_dir"`
	DBPath            string       `json:"db_path"`
	MediaDir          string       `json:"media_dir"`
	OverriddenByFlag  bool         `json:"overridden_by_flag"`
	RestartRequired   bool         `json:"restart_required"`
	BackupDir         string       `json:"backup_dir"`
	AutoBackup        bool         `json:"auto_backup"`
	BackupRetention   int          `json:"backup_retention"`
	LastBackupAt      string       `json:"last_backup_at"`
	LastBackupPath    string       `json:"last_backup_path"`
	Stats             storageStats `json:"stats"`
}

type migrationStatus struct {
	State       string `json:"state"` // "idle", "running", "done", "error"
	SourceDir   string `json:"source_dir"`
	DestDir     string `json:"dest_dir"`
	TotalFiles  int    `json:"total_files"`
	CopiedFiles int    `json:"copied_files"`
	TotalBytes  int64  `json:"total_bytes"`
	CopiedBytes int64  `json:"copied_bytes"`
	CurrentFile string `json:"current_file"`
	Error       string `json:"error,omitempty"`
}

type migrationManager struct {
	mu     sync.Mutex
	status migrationStatus
}

func (m *migrationManager) snapshot() migrationStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.State == "" {
		return migrationStatus{State: "idle"}
	}
	return m.status
}

func (m *migrationManager) start(srcDir, destDir string, resetToDefault bool) (migrationStatus, error) {
	cleanSrc := filepath.Clean(srcDir)
	cleanDest := filepath.Clean(destDir)
	if !filepath.IsAbs(cleanDest) {
		return migrationStatus{}, errors.New(`The data folder must be a full path, such as D:\board-data.`)
	}
	if strings.EqualFold(cleanSrc, cleanDest) {
		return migrationStatus{}, errors.New("That is already the active data folder.")
	}
	if isSubPath(cleanSrc, cleanDest) {
		return migrationStatus{}, errors.New("The new data folder cannot be inside the current data folder.")
	}
	if info, err := os.Stat(cleanDest); err == nil && !info.IsDir() {
		return migrationStatus{}, errors.New("That path is a file, not a folder.")
	}

	m.mu.Lock()
	if m.status.State == "running" {
		m.mu.Unlock()
		return migrationStatus{}, errors.New("A data migration is already in progress.")
	}
	m.status = migrationStatus{
		State:     "running",
		SourceDir: cleanSrc,
		DestDir:   cleanDest,
	}
	initial := m.status
	m.mu.Unlock()

	go m.runCopy(cleanSrc, cleanDest, resetToDefault)
	return initial, nil
}

type copyItem struct {
	rel  string
	src  string
	dst  string
	size int64
}

func (m *migrationManager) runCopy(srcDir, destDir string, resetToDefault bool) {
	fail := func(err error) {
		m.mu.Lock()
		m.status.State = "error"
		m.status.Error = err.Error()
		m.mu.Unlock()
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		fail(fmt.Errorf("creating destination folder: %w", err))
		return
	}

	var items []copyItem
	var totalBytes int64

	// Include database files (main DB + WAL/SHM if present).
	for _, name := range []string{"board.db", "board.db-wal", "board.db-shm"} {
		p := filepath.Join(srcDir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			items = append(items, copyItem{rel: name, src: p, dst: filepath.Join(destDir, name), size: info.Size()})
			totalBytes += info.Size()
		}
	}

	// Include media and orphans folders (skip board.lock and live webview cache).
	for _, sub := range []string{"media", "orphans"} {
		root := filepath.Join(srcDir, sub)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			rel, err := filepath.Rel(srcDir, p)
			if err != nil {
				return nil
			}
			items = append(items, copyItem{rel: rel, src: p, dst: filepath.Join(destDir, rel), size: info.Size()})
			totalBytes += info.Size()
			return nil
		})
	}

	m.mu.Lock()
	m.status.TotalFiles = len(items)
	m.status.TotalBytes = totalBytes
	m.mu.Unlock()

	buf := make([]byte, 256*1024)
	for _, item := range items {
		m.mu.Lock()
		m.status.CurrentFile = item.rel
		m.mu.Unlock()

		if err := os.MkdirAll(filepath.Dir(item.dst), 0o755); err != nil {
			fail(fmt.Errorf("creating folder for %s: %w", item.rel, err))
			return
		}
		if err := m.copyOne(item.src, item.dst, buf); err != nil {
			fail(fmt.Errorf("copying %s: %w", item.rel, err))
			return
		}

		m.mu.Lock()
		m.status.CopiedFiles++
		m.mu.Unlock()
	}

	cfgDir := destDir
	if resetToDefault {
		cfgDir = ""
	}
	cfg, _ := loadConfig()
	cfg.DataDir = cfgDir
	if err := saveConfig(cfg); err != nil {
		fail(fmt.Errorf("saving new data folder setting: %w", err))
		return
	}

	m.mu.Lock()
	m.status.CurrentFile = ""
	m.status.CopiedBytes = m.status.TotalBytes
	m.status.State = "done"
	m.mu.Unlock()
}

func (m *migrationManager) copyOne(src, dst string, buf []byte) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		if out != nil {
			out.Close()
		}
	}()

	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			m.mu.Lock()
			m.status.CopiedBytes += int64(n)
			m.mu.Unlock()
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	err = out.Close()
	out = nil
	return err
}

func isSubPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && !strings.HasPrefix(rel, "..")
}

type folderPickerFunc func(initialDir string) (string, error)

func pickFolderPowerShell(initialDir string) (string, error) {
	script := `Add-Type -AssemblyName System.Windows.Forms
$d = New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description = "Choose data folder for Review board"
$d.UseDescriptionForTitle = $true
if (Test-Path $env:ILGAMPAN_PICK_DIR) { $d.SelectedPath = $env:ILGAMPAN_PICK_DIR }
if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { Write-Output $d.SelectedPath }`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", script)
	cmd.Env = append(os.Environ(), "ILGAMPAN_PICK_DIR="+initialDir)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func settingsRoutes(b *board.Board, activeDataDir string, overriddenByFlag bool, pickFolder folderPickerFunc) func(*http.ServeMux) {
	migrator := &migrationManager{}
	backuper := &backupManager{}
	if !overriddenByFlag {
		maybeRunAutoBackup(backuper, b, activeDataDir)
	}
	if pickFolder == nil {
		pickFolder = pickFolderPowerShell
	}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
			resp, err := buildSettingsResponse(r.Context(), b, activeDataDir, overriddenByFlag)
			if err != nil {
				writeSettingsError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeSettingsJSON(w, http.StatusOK, resp)
		})

		mux.HandleFunc("PATCH /api/settings", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				DataDir *string `json:"data_dir"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeSettingsError(w, http.StatusBadRequest, "Invalid JSON body.")
				return
			}
			if in.DataDir == nil {
				writeSettingsError(w, http.StatusBadRequest, `The field "data_dir" is required.`)
				return
			}
			dir := strings.TrimSpace(*in.DataDir)
			if dir != "" {
				if !filepath.IsAbs(dir) {
					writeSettingsError(w, http.StatusBadRequest, `The data folder must be a full path, such as D:\board-data.`)
					return
				}
				dir = filepath.Clean(dir)
				if info, err := os.Stat(dir); err == nil && !info.IsDir() {
					writeSettingsError(w, http.StatusBadRequest, "That path is a file, not a folder.")
					return
				}
			}
			cfg, _ := loadConfig()
			cfg.DataDir = dir
			if err := saveConfig(cfg); err != nil {
				writeSettingsError(w, http.StatusInternalServerError, "Could not save settings: "+err.Error())
				return
			}
			resp, err := buildSettingsResponse(r.Context(), b, activeDataDir, overriddenByFlag)
			if err != nil {
				writeSettingsError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeSettingsJSON(w, http.StatusOK, resp)
		})

		mux.HandleFunc("POST /api/settings/pick-folder", func(w http.ResponseWriter, r *http.Request) {
			chosen, err := pickFolder(activeDataDir)
			if err != nil {
				writeSettingsError(w, http.StatusInternalServerError, "Could not open folder picker: "+err.Error())
				return
			}
			chosen = strings.TrimSpace(chosen)
			writeSettingsJSON(w, http.StatusOK, map[string]any{
				"path":      chosen,
				"cancelled": chosen == "",
			})
		})

		mux.HandleFunc("GET /api/settings/migrate", func(w http.ResponseWriter, r *http.Request) {
			writeSettingsJSON(w, http.StatusOK, migrator.snapshot())
		})

		mux.HandleFunc("POST /api/settings/migrate", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				DataDir string `json:"data_dir"`
				Reset   bool   `json:"reset"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeSettingsError(w, http.StatusBadRequest, "Invalid JSON body.")
				return
			}
			dest := strings.TrimSpace(in.DataDir)
			if in.Reset {
				if def, err := defaultDataDir(); err == nil {
					dest = def
				}
			}
			st, err := migrator.start(activeDataDir, dest, in.Reset)
			if err != nil {
				writeSettingsError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeSettingsJSON(w, http.StatusAccepted, st)
		})

		mux.HandleFunc("PATCH /api/settings/backup", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				BackupDir       *string `json:"backup_dir"`
				AutoBackup      *bool   `json:"auto_backup"`
				BackupRetention *int    `json:"backup_retention"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeSettingsError(w, http.StatusBadRequest, "Invalid JSON body.")
				return
			}
			cfg, _ := loadConfig()
			if in.BackupDir != nil {
				dir := strings.TrimSpace(*in.BackupDir)
				if dir != "" {
					if !filepath.IsAbs(dir) {
						writeSettingsError(w, http.StatusBadRequest, `The backup folder must be a full path, such as D:\Ilgampan-Backups.`)
						return
					}
					dir = filepath.Clean(dir)
				}
				cfg.BackupDir = dir
			}
			if in.AutoBackup != nil {
				cfg.AutoBackup = *in.AutoBackup
			}
			if in.BackupRetention != nil {
				if *in.BackupRetention < 1 || *in.BackupRetention > 100 {
					writeSettingsError(w, http.StatusBadRequest, "Retention must be between 1 and 100 backups.")
					return
				}
				cfg.BackupRetention = *in.BackupRetention
			}
			if err := saveConfig(cfg); err != nil {
				writeSettingsError(w, http.StatusInternalServerError, "Could not save backup settings: "+err.Error())
				return
			}
			resp, err := buildSettingsResponse(r.Context(), b, activeDataDir, overriddenByFlag)
			if err != nil {
				writeSettingsError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeSettingsJSON(w, http.StatusOK, resp)
		})

		mux.HandleFunc("GET /api/settings/backup/status", func(w http.ResponseWriter, r *http.Request) {
			writeSettingsJSON(w, http.StatusOK, backuper.snapshot())
		})

		mux.HandleFunc("POST /api/settings/backup/run", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				BackupDir string `json:"backup_dir"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			cfg, _ := loadConfig()
			targetDir := strings.TrimSpace(in.BackupDir)
			if targetDir == "" {
				targetDir = cfg.BackupDir
			}
			retention := cfg.BackupRetention
			if retention <= 0 {
				retention = 5
			}
			st, err := backuper.start(b, activeDataDir, targetDir, retention)
			if err != nil {
				writeSettingsError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeSettingsJSON(w, http.StatusAccepted, st)
		})

		mux.HandleFunc("POST /api/settings/open", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Target string `json:"target"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeSettingsError(w, http.StatusBadRequest, "Invalid JSON body.")
				return
			}
			var targetPath string
			var selectFile bool
			mig := migrator.snapshot()
			bak := backuper.snapshot()
			cfg, _ := loadConfig()
			switch in.Target {
			case "data":
				targetPath = activeDataDir
			case "db":
				targetPath = filepath.Join(activeDataDir, "board.db")
				selectFile = true
			case "media":
				targetPath = filepath.Join(activeDataDir, "media")
			case "source":
				targetPath = mig.SourceDir
			case "dest":
				targetPath = mig.DestDir
			case "backup":
				targetPath = cfg.BackupDir
			case "last_backup":
				if bak.DestDir != "" {
					targetPath = bak.DestDir
				} else {
					targetPath = cfg.LastBackupPath
				}
			default:
				writeSettingsError(w, http.StatusBadRequest, `Unknown target. Use "data", "db", "media", "source", "dest", "backup", or "last_backup".`)
				return
			}
			if targetPath == "" {
				writeSettingsError(w, http.StatusBadRequest, "No folder is available for that target.")
				return
			}
			if _, err := os.Stat(targetPath); err != nil {
				writeSettingsError(w, http.StatusNotFound, "That path does not exist yet: "+targetPath)
				return
			}
			if err := openInExplorer(targetPath, selectFile); err != nil {
				writeSettingsError(w, http.StatusInternalServerError, "Could not open File Explorer: "+err.Error())
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		mux.HandleFunc("POST /api/projects/{id}/open-repo", func(w http.ResponseWriter, r *http.Request) {
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil || id < 1 {
				writeSettingsError(w, http.StatusBadRequest, "Invalid project id.")
				return
			}
			projects, err := b.Projects(r.Context())
			if err != nil {
				writeSettingsError(w, http.StatusInternalServerError, err.Error())
				return
			}
			var repo string
			found := false
			for _, p := range projects {
				if p.ID == id {
					repo = strings.TrimSpace(p.RepoTag)
					found = true
					break
				}
			}
			if !found {
				writeSettingsError(w, http.StatusNotFound, "Project not found.")
				return
			}
			if repo == "" || !filepath.IsAbs(repo) {
				writeSettingsError(w, http.StatusBadRequest, "This project does not have a local folder path set.")
				return
			}
			clean := filepath.Clean(repo)
			info, err := os.Stat(clean)
			if err != nil {
				writeSettingsError(w, http.StatusBadRequest, "Folder does not exist: "+clean)
				return
			}
			if !info.IsDir() {
				writeSettingsError(w, http.StatusBadRequest, "Path is not a folder: "+clean)
				return
			}
			if err := openInExplorer(clean, false); err != nil {
				writeSettingsError(w, http.StatusInternalServerError, "Could not open File Explorer: "+err.Error())
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		mux.HandleFunc("POST /api/open-local-file", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Path string `json:"path"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeSettingsError(w, http.StatusBadRequest, "Invalid JSON body.")
				return
			}
			p := strings.TrimSpace(in.Path)
			if p == "" || !filepath.IsAbs(p) {
				writeSettingsError(w, http.StatusBadRequest, "Local file path must be an absolute path.")
				return
			}
			clean := filepath.Clean(p)
			info, err := os.Stat(clean)
			if err != nil {
				writeSettingsError(w, http.StatusNotFound, "Local file not found: "+clean)
				return
			}
			if err := openInExplorer(clean, !info.IsDir()); err != nil {
				writeSettingsError(w, http.StatusInternalServerError, "Could not open File Explorer: "+err.Error())
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
}

func buildSettingsResponse(ctx context.Context, b *board.Board, activeDataDir string, overriddenByFlag bool) (settingsResponse, error) {
	cfg, _ := loadConfig()
	defDir := activeDataDir
	if def, err := defaultDataDir(); err == nil {
		defDir = def
	}
	wantDir := defDir
	if cfg.DataDir != "" {
		wantDir = filepath.Clean(cfg.DataDir)
	}
	stats := collectStorageStats(ctx, b, activeDataDir)
	retention := cfg.BackupRetention
	if retention <= 0 {
		retention = 5
	}
	return settingsResponse{
		DataDir:           activeDataDir,
		DefaultDataDir:    defDir,
		ConfiguredDataDir: cfg.DataDir,
		DBPath:            filepath.Join(activeDataDir, "board.db"),
		MediaDir:          filepath.Join(activeDataDir, "media"),
		OverriddenByFlag:  overriddenByFlag,
		RestartRequired:   !overriddenByFlag && !strings.EqualFold(filepath.Clean(activeDataDir), filepath.Clean(wantDir)),
		BackupDir:         cfg.BackupDir,
		AutoBackup:        cfg.AutoBackup,
		BackupRetention:   retention,
		LastBackupAt:      cfg.LastBackupAt,
		LastBackupPath:    cfg.LastBackupPath,
		Stats:             stats,
	}, nil
}

func collectStorageStats(ctx context.Context, b *board.Board, dataDir string) storageStats {
	s := storageStats{
		ByType: map[string]fileTypeStat{
			"image": {},
			"audio": {},
			"video": {},
			"other": {},
		},
	}
	for _, name := range []string{"board.db", "board.db-wal", "board.db-shm"} {
		if info, err := os.Stat(filepath.Join(dataDir, name)); err == nil && !info.IsDir() {
			s.DBBytes += info.Size()
		}
	}
	_ = filepath.WalkDir(filepath.Join(dataDir, "media"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		sz := info.Size()
		s.MediaBytes += sz
		s.TotalFiles++
		kind := mediaKindFromExt(filepath.Ext(d.Name()))
		st := s.ByType[kind]
		st.Count++
		st.Bytes += sz
		s.ByType[kind] = st
		return nil
	})
	s.OrphansBytes = dirBytes(filepath.Join(dataDir, "orphans"))
	s.WebviewBytes = dirBytes(filepath.Join(dataDir, "webview"))
	s.TotalBytes = dirBytes(dataDir)

	if projects, err := b.Projects(ctx); err == nil {
		s.ProjectCount = len(projects)
		for _, p := range projects {
			s.IssueCount += p.Counts.Open + p.Counts.InProgress + p.Counts.Blocked + p.Counts.Review + p.Counts.Closed
		}
	}
	return s
}

func dirBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func mediaKindFromExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".bmp", ".svg":
		return "image"
	case ".wav", ".mp3", ".ogg", ".flac", ".m4a", ".aac", ".opus":
		return "audio"
	case ".mp4", ".webm", ".mov", ".mkv", ".avi":
		return "video"
	default:
		return "other"
	}
}

func openInExplorer(path string, selectFile bool) error {
	clean := filepath.Clean(path)
	if selectFile {
		return exec.Command("explorer.exe", "/select,"+clean).Start()
	}
	return exec.Command("explorer.exe", clean).Start()
}

func writeSettingsJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"Internal error"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

func writeSettingsError(w http.ResponseWriter, status int, message string) {
	writeSettingsJSON(w, status, map[string]string{"error": message})
}
