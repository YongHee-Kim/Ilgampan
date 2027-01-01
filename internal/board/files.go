package board

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ilgampan/internal/db"
)

// How a file is stored, so that rows and files always agree:
//
//  1. Copy it to a temporary name in the media folder. This can be slow, so it
//     happens before the database is locked.
//  2. In one short transaction, add the row, which gives the id, and rename the
//     file to it.
//  3. Commit. If anything failed since step 1, remove the file again.
//
// If the program is killed, the worst case is a file without a row, which the
// next start moves to the orphans folder. A row never exists without its file.
//
// Deleting goes the other way for the same reason: first the row, then the file.
//
// A file is deleted only if the board knows that it isn't wanted: a temporary
// file, a file whose save failed, or one whose row was deleted just before. Any
// other file without a row is kept as an orphan, because after a database is
// lost or replaced, every file looks like that.

const draftLifetime = 24 * time.Hour

// Folders in the data folder.
const (
	mediaFolder   = "media"
	orphansFolder = "orphans"
)

// stagedFile is a complete copy under a temporary name.
type stagedFile struct {
	temp     string
	filename string
	ext      string
	set      string
	version  string
	size     int64
}

// readError is a failure of the source, as opposed to the media folder.
type readError struct{ error }

func (e readError) Unwrap() error { return e.error }

// sourceReader stops when ctx ends and marks errors of the source.
type sourceReader struct {
	ctx context.Context
	r   io.Reader
}

func (s sourceReader) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := s.r.Read(p)
	if err != nil && err != io.EOF {
		err = readError{err}
	}
	return n, err
}

// stage copies src to a new temporary file. It leaves nothing behind if it
// fails. Otherwise the caller must discard the file; that does nothing once the
// file has been moved into place.
func (b *Board) stage(ctx context.Context, src io.Reader) (temp string, size int64, err error) {
	defer func() { err = b.inDataFolder(err) }()
	temp = "upload-" + rand.Text() + ".tmp"
	f, err := b.media.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", 0, fmt.Errorf("create a temporary file: %w", err)
	}
	// One byte more than allowed shows that the file is too large.
	size, err = io.Copy(f, io.LimitReader(sourceReader{ctx, src}, b.maxBytes+1))
	if err == nil && size > b.maxBytes {
		err = b.tooLarge("The file")
	}
	if err == nil {
		err = f.Sync() // The row must not outlive the content in a power cut.
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		b.discard(temp)
		return "", 0, err
	}
	return temp, size, nil
}

// MaxFileBytes is the largest size of one file.
func (b *Board) MaxFileBytes() int64 { return b.maxBytes }

func (b *Board) tooLarge(what string) error {
	limit := fmt.Sprintf("%d bytes", b.maxBytes)
	if b.maxBytes%(1<<20) == 0 {
		limit = fmt.Sprintf("%d MB", b.maxBytes>>20)
	}
	return problem(KindTooLarge, nil, "%s is larger than the limit of %s.", what, limit)
}

// discard removes a file that may not exist. If that fails, it
// logs why and leaves the rest to the next start.
func (b *Board) discard(name string) {
	if err := b.media.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("Left %s in the media folder: %v", name, err)
	}
}

// filingTx is a write transaction that can also store files.
type filingTx struct {
	*db.Writer
	b      *Board
	folder string          // The issue's folder, if this transaction needed it
	placed []db.Attachment // Files that were moved into place
}

// store adds the row for a staged file and moves the file into place. A nil
// commentID is for drafts and files of the issue body.
func (t *filingTx) store(ctx context.Context, f stagedFile, issueID int64, commentID *int64, draft bool) (Attachment, error) {
	_, mime := mediaTypeOf(f.ext)
	a, err := t.AddAttachment(ctx, db.NewAttachment{
		IssueID: issueID, CommentID: commentID, Set: f.set, Version: f.version,
		Filename: f.filename, Ext: f.ext, MimeType: mime, SizeBytes: f.size, Draft: draft,
	})
	if err != nil {
		return Attachment{}, err
	}
	t.folder = folderName(a.ProjectSlug, a.IssueNumber)
	if err := t.b.media.MkdirAll(t.folder, 0o755); err != nil {
		return Attachment{}, fmt.Errorf("create the issue's media folder: %w", err)
	}
	// Rename would replace an existing file. The row is new, so such a file has
	// no row of its own. It can be left from a failed clean-up.
	if info, err := t.b.media.Lstat(storedPath(a)); err == nil && info.Mode().IsRegular() {
		if err := t.b.moveToOrphans(t.folder, storedName(a)); err != nil {
			return Attachment{}, fmt.Errorf("move an existing file out of the way: %w", err)
		}
		log.Printf("Moved %s, which had no record, to %s", storedPath(a), filepath.Join(t.b.dataDir, orphansFolder, t.folder))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Attachment{}, fmt.Errorf("the place of an attachment is taken: %s (%w)", storedPath(a), cmp.Or(err, fs.ErrExist))
	}
	if err := t.b.media.Rename(f.temp, storedPath(a)); err != nil {
		return Attachment{}, fmt.Errorf("move an attachment into place: %w", err)
	}
	t.placed = append(t.placed, a)
	return newAttachment(a), nil
}

// updateWithFiles is like db.Update, and also removes the stored files again if
// the transaction doesn't commit.
func (b *Board) updateWithFiles(ctx context.Context, fn func(*filingTx) error) error {
	b.filing.Lock()
	defer b.filing.Unlock()
	t := &filingTx{b: b}
	err := b.update(ctx, func(w *db.Writer) error {
		t.Writer = w
		return fn(t)
	})
	if err == nil {
		return nil
	}
	for _, a := range t.placed {
		// Make sure that the row really is gone. If that can't be found out,
		// keep the file: a spare file does no harm, but a missing one does.
		if _, rowErr := b.db.GetAttachment(context.WithoutCancel(ctx), a.ID); !errors.Is(rowErr, db.ErrNotFound) {
			log.Printf("Kept %s after a failed save, because its record may exist: %v", storedPath(a), rowErr)
			continue
		}
		b.discard(storedPath(a))
	}
	if t.folder != "" {
		b.removeIfEmpty(t.folder)
	}
	return err
}

// cleanUp deals with what earlier runs left behind. It runs before the board is
// used, so nothing else is reading or writing.
func (b *Board) cleanUp(ctx context.Context) error {
	// First, migrate any legacy media/<issue_id>/<file> files into
	// media/<project_slug>/<issue_number>/<file>.
	b.migrateLegacyMedia(ctx)

	var drafts []db.Attachment
	err := b.db.Update(ctx, func(w *db.Writer) (err error) {
		drafts, err = w.ListDraftsBefore(ctx, b.now().Add(-draftLifetime))
		if err != nil {
			return err
		}
		for _, d := range drafts {
			if err := w.DeleteAttachment(ctx, d.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, d := range drafts {
		b.discard(storedPath(d))
		b.removeIfEmpty(folderName(d.ProjectSlug, d.IssueNumber))
	}

	// The names of the files that belong in each folder (<slug>/<number>).
	keep := map[string]map[string]bool{}
	err = b.db.View(ctx, func(r *db.Reader) error {
		ids, err := r.AttachmentIDs(ctx)
		if err != nil {
			return err
		}
		for _, attachmentIDs := range ids {
			for _, id := range attachmentIDs {
				a, err := r.GetAttachment(ctx, id)
				if err != nil {
					return err
				}
				folder := folderName(a.ProjectSlug, a.IssueNumber)
				if keep[folder] == nil {
					keep[folder] = map[string]bool{}
				}
				keep[folder][storedName(a)] = true
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	entries, err := b.readDir(".")
	if err != nil {
		return err
	}
	orphans := 0
	for _, e := range entries {
		switch {
		case e.Type().IsRegular() && tempPattern.MatchString(e.Name()):
			b.discard(e.Name())
		// Links and junctions aren't directories here, so they are never entered.
		case e.IsDir() && slugFolderPattern.MatchString(e.Name()):
			subEntries, err := b.readDir(e.Name())
			if err != nil {
				log.Printf("Skipped %s in the media folder: %v", e.Name(), err)
				continue
			}
			for _, sub := range subEntries {
				if sub.IsDir() && folderPattern.MatchString(sub.Name()) {
					subFolder := filepath.Join(e.Name(), sub.Name())
					orphans += b.setOrphansAside(subFolder, keep[subFolder])
				}
			}
			// Also clean any leftover untracked regular files in legacy numeric folders.
			if folderPattern.MatchString(e.Name()) {
				orphans += b.setOrphansAside(e.Name(), nil)
			} else {
				b.removeIfEmpty(e.Name())
			}
		}
	}
	if orphans > 0 {
		log.Printf("Found files without a record in the database: %d. They were moved, not deleted, to %s",
			orphans, filepath.Join(b.dataDir, orphansFolder))
	}
	return nil
}

// migrateLegacyMedia moves tracked files from the old media/<issue_id>/<file>
// layout into media/<project_slug>/<issue_number>/<file>. It never overwrites
// an existing destination file and removes empty legacy folders afterwards.
func (b *Board) migrateLegacyMedia(ctx context.Context) {
	var all []db.Attachment
	err := b.db.View(ctx, func(r *db.Reader) error {
		ids, err := r.AttachmentIDs(ctx)
		if err != nil {
			return err
		}
		for _, attachmentIDs := range ids {
			for _, id := range attachmentIDs {
				a, err := r.GetAttachment(ctx, id)
				if err != nil {
					return err
				}
				all = append(all, a)
			}
		}
		return nil
	})
	if err != nil || len(all) == 0 {
		return
	}
	moved := 0
	legacyFolders := map[string]bool{}
	for _, a := range all {
		legacyDir := legacyFolderName(a.IssueID)
		legacyRel := filepath.Join(legacyDir, storedName(a))
		newDir := folderName(a.ProjectSlug, a.IssueNumber)
		newRel := filepath.Join(newDir, storedName(a))
		info, err := b.media.Lstat(legacyRel)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if _, err := b.media.Lstat(newRel); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := b.media.MkdirAll(newDir, 0o755); err != nil {
			log.Printf("Could not create %s while migrating %s: %v", newDir, legacyRel, err)
			continue
		}
		if err := b.media.Rename(legacyRel, newRel); err != nil {
			log.Printf("Could not migrate %s to %s: %v", legacyRel, newRel, err)
			continue
		}
		moved++
		legacyFolders[legacyDir] = true
	}
	for dir := range legacyFolders {
		b.removeIfEmpty(dir)
	}
	if moved > 0 {
		log.Printf("Migrated %d media file(s) to project-slug/issue-number folders.", moved)
	}
}

// setOrphansAside moves the stored files in an issue's folder, except those to
// keep, to the orphans folder, and returns how many. It then removes the folder
// if it is empty. Files that the board didn't name stay where they are.
// Failures are logged and skipped.
func (b *Board) setOrphansAside(folder string, keep map[string]bool) (moved int) {
	entries, err := b.readDir(folder)
	if err != nil {
		log.Printf("Skipped %s in the media folder: %v", folder, err)
		return 0
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !storedPattern.MatchString(e.Name()) || keep[e.Name()] {
			continue
		}
		if err := b.moveToOrphans(folder, e.Name()); err != nil {
			log.Printf("Left %s in the media folder, although it has no record: %v", filepath.Join(folder, e.Name()), err)
			continue
		}
		moved++
	}
	b.removeIfEmpty(folder)
	return moved
}

// moveToOrphans moves a file from an issue's media folder to the same folder in
// orphans. If that name is taken, it adds a number. Nothing else writes there,
// because the caller holds filing or the board isn't in use yet.
func (b *Board) moveToOrphans(folder, name string) error {
	dir := filepath.Join(orphansFolder, folder)
	if err := b.data.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	ext := filepath.Ext(name)
	target := filepath.Join(dir, name)
	for n := 2; ; n++ {
		_, err := b.data.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			return b.data.Rename(filepath.Join(mediaFolder, folder, name), target)
		}
		if err != nil {
			return err
		}
		target = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), n, ext))
	}
}

// removeIfEmpty removes an issue's media folder (and its parent project folder,
// if also empty). It never removes a link or a file with that name.
func (b *Board) removeIfEmpty(folder string) {
	if info, err := b.media.Lstat(folder); err == nil && info.IsDir() {
		if err := b.media.Remove(folder); err == nil {
			parent := filepath.Dir(folder)
			if parent != "." && parent != folder {
				if pinfo, err := b.media.Lstat(parent); err == nil && pinfo.IsDir() {
					_ = b.media.Remove(parent)
				}
			}
		}
	}
}

func (b *Board) readDir(name string) ([]fs.DirEntry, error) {
	d, err := b.media.Open(name)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.ReadDir(-1)
}

// mediaPath is the absolute path of an issue's media folder.
func (b *Board) mediaPath(projectSlug string, issueNumber int64) string {
	return filepath.Join(b.mediaDir, projectSlug, strconv.FormatInt(issueNumber, 10))
}
