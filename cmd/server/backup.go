package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ilgampan/internal/board"
)

const backupPrefix = "ilgampan-backup-"

type backupStatus struct {
	State       string `json:"state"` // "idle", "running", "done", "error"
	DestDir     string `json:"dest_dir"`
	TotalFiles  int    `json:"total_files"`
	CopiedFiles int    `json:"copied_files"`
	TotalBytes  int64  `json:"total_bytes"`
	CopiedBytes int64  `json:"copied_bytes"`
	CurrentFile string `json:"current_file"`
	Error       string `json:"error,omitempty"`
}

type backupManager struct {
	mu     sync.Mutex
	status backupStatus
}

func (m *backupManager) snapshot() backupStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.State == "" {
		return backupStatus{State: "idle"}
	}
	return m.status
}

func (m *backupManager) start(b *board.Board, dataDir, backupRoot string, retention int) (backupStatus, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(backupRoot))
	if cleanRoot == "" || !filepath.IsAbs(cleanRoot) {
		return backupStatus{}, errors.New(`The backup folder must be a full path, such as D:\Ilgampan-Backups.`)
	}
	if isSubPath(filepath.Clean(dataDir), cleanRoot) || strings.EqualFold(filepath.Clean(dataDir), cleanRoot) {
		return backupStatus{}, errors.New("The backup folder cannot be the same as or inside the active data folder.")
	}
	if info, err := os.Stat(cleanRoot); err == nil && !info.IsDir() {
		return backupStatus{}, errors.New("That backup path is a file, not a folder.")
	}

	snapName := backupPrefix + time.Now().Format("2006-01-02-150405")
	snapDir := filepath.Join(cleanRoot, snapName)

	m.mu.Lock()
	if m.status.State == "running" {
		m.mu.Unlock()
		return backupStatus{}, errors.New("A backup is already in progress.")
	}
	m.status = backupStatus{
		State:   "running",
		DestDir: snapDir,
	}
	initial := m.status
	m.mu.Unlock()

	go m.runBackup(b, filepath.Clean(dataDir), cleanRoot, snapDir, retention)
	return initial, nil
}

func (m *backupManager) runBackup(b *board.Board, dataDir, backupRoot, snapDir string, retention int) {
	fail := func(err error) {
		m.mu.Lock()
		m.status.State = "error"
		m.status.Error = err.Error()
		m.mu.Unlock()
	}

	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		fail(fmt.Errorf("creating backup folder: %w", err))
		return
	}

	// Step 1: live-safe SQLite snapshot via VACUUM INTO.
	m.mu.Lock()
	m.status.CurrentFile = "board.db"
	m.mu.Unlock()

	dbDest := filepath.Join(snapDir, "board.db")
	if err := b.BackupDB(context.Background(), dbDest); err != nil {
		fail(fmt.Errorf("backing up database: %w", err))
		return
	}

	// Step 2: collect media (and orphans) files to copy.
	var items []copyItem
	var totalBytes int64
	if info, err := os.Stat(dbDest); err == nil {
		totalBytes += info.Size()
	}
	for _, sub := range []string{"media", "orphans"} {
		root := filepath.Join(dataDir, sub)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			rel, err := filepath.Rel(dataDir, p)
			if err != nil {
				return nil
			}
			items = append(items, copyItem{rel: rel, src: p, dst: filepath.Join(snapDir, rel), size: info.Size()})
			totalBytes += info.Size()
			return nil
		})
	}

	dbSize := int64(0)
	if info, err := os.Stat(dbDest); err == nil {
		dbSize = info.Size()
	}

	m.mu.Lock()
	m.status.TotalFiles = len(items) + 1
	m.status.CopiedFiles = 1
	m.status.TotalBytes = totalBytes
	m.status.CopiedBytes = dbSize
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
		if err := m.copyFile(item.src, item.dst, buf); err != nil {
			fail(fmt.Errorf("copying %s: %w", item.rel, err))
			return
		}
		m.mu.Lock()
		m.status.CopiedFiles++
		m.mu.Unlock()
	}

	// Prune old backups beyond retention limit if configured.
	if retention > 0 {
		pruneBackups(backupRoot, retention)
	}

	// Record last backup metadata in settings.json.
	if cfg, err := loadConfig(); err == nil {
		cfg.LastBackupAt = time.Now().UTC().Format(time.RFC3339)
		cfg.LastBackupPath = snapDir
		_ = saveConfig(cfg)
	}

	m.mu.Lock()
	m.status.CurrentFile = ""
	m.status.CopiedBytes = m.status.TotalBytes
	m.status.State = "done"
	m.mu.Unlock()
}

func (m *backupManager) copyFile(src, dst string, buf []byte) error {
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
	err = out.Close()
	out = nil
	return err
}

func pruneBackups(backupRoot string, keep int) {
	if keep < 1 {
		return
	}
	entries, err := os.ReadDir(backupRoot)
	if err != nil {
		return
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), backupPrefix) {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs) // Oldest first (YYYY-MM-DD-HHMMSS).
	for len(dirs) > keep {
		oldest := filepath.Join(backupRoot, dirs[0])
		_ = os.RemoveAll(oldest)
		dirs = dirs[1:]
	}
}

// maybeRunAutoBackup triggers a background backup on startup if automatic
// backups are enabled and more than 24 hours have passed since the last backup.
func maybeRunAutoBackup(m *backupManager, b *board.Board, dataDir string) {
	cfg, err := loadConfig()
	if err != nil || !cfg.AutoBackup || cfg.BackupDir == "" {
		return
	}
	if cfg.LastBackupAt != "" {
		if last, err := time.Parse(time.RFC3339, cfg.LastBackupAt); err == nil && time.Since(last) < 24*time.Hour {
			return
		}
	}
	retention := cfg.BackupRetention
	if retention <= 0 {
		retention = 5
	}
	if _, err := m.start(b, dataDir, cfg.BackupDir, retention); err != nil {
		log.Printf("Automatic backup skipped: %v", err)
	}
}
