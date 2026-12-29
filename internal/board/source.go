package board

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// source is an agent's file, opened and checked. Copying from the same handle
// makes sure that what was checked is what is copied.
type source struct {
	*os.File
	path string // As the agent gave it
	info fs.FileInfo
}

// openSource opens a file that an agent wants to attach.
func (b *Board) openSource(path string) (*source, error) {
	local, err := localPath(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(local)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, problem(KindInvalid, err, `File not found: "%s".`, path)
	case err != nil:
		return nil, problem(KindInvalid, err, `Can't open "%s". Another program may be using it, or access is denied.`, path)
	}
	info, err := f.Stat()
	switch {
	case err != nil:
		err = problem(KindInvalid, err, `Can't read "%s".`, path)
	case info.IsDir():
		err = invalid(`"%s" is a folder. Give the path of a file.`, path)
	case !info.Mode().IsRegular():
		err = invalid(`"%s" isn't an ordinary file.`, path)
	case info.Size() > b.maxBytes:
		err = b.tooLarge(`"` + path + `"`)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return &source{File: f, path: path, info: info}, nil
}

// unchanged returns an error if the file is different from when it was opened.
func (s *source) unchanged(copied int64) error {
	info, err := s.Stat()
	if err != nil {
		return problem(KindInvalid, err, `Can't read "%s".`, s.path)
	}
	if copied != s.info.Size() || info.Size() != s.info.Size() || !info.ModTime().Equal(s.info.ModTime()) {
		return invalid(`"%s" changed while it was being copied. Try again when it is finished.`, s.path)
	}
	return nil
}

// localPath checks that a path leads to a local drive, and follows links itself
// so that one can't lead elsewhere. Merely opening a network path can hang, or
// send the user's credentials to another computer.
func localPath(path string) (string, error) {
	next := path
	for range 40 {
		clean, reason := checkPath(next)
		if reason != "" {
			return "", invalid(`Can't attach "%s": %s.`, strings.ToValidUTF8(path, "?"), reason)
		}
		target, ok := followLink(clean)
		if !ok {
			return clean, nil
		}
		next = target
	}
	return "", invalid(`Can't attach "%s": it goes through too many links.`, path)
}

// checkPath returns the path in its shortest form, or the reason to refuse it.
// It doesn't touch the file system.
func checkPath(path string) (clean, reason string) {
	if !utf8.ValidString(path) || strings.ContainsRune(path, 0) {
		return "", "the path isn't valid text"
	}
	path = strings.ReplaceAll(path, "/", `\`)
	if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, `\??\`) {
		return "", "network and device paths aren't allowed. Copy the file to a local drive first"
	}
	if len(path) < 3 || !isLetter(path[0]) || path[1:3] != `:\` {
		return "", `the path must be absolute, such as C:\work\file.wav`
	}
	path = filepath.Clean(path)
	rest := path[3:]
	switch {
	case strings.Contains(rest, ":"):
		return "", "a file name can't contain a colon"
	case rest != "" && !filepath.IsLocal(rest):
		return "", "it is the name of a device, not a file"
	case isRemoteDrive(path[:3]):
		return "", "it is on a network drive. Copy the file to a local drive first"
	}
	return path, ""
}

func isLetter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

// followLink replaces the first symbolic link or junction in a clean path with
// its target. It reports false if there is none.
func followLink(path string) (string, bool) {
	for i := 4; i <= len(path); i++ {
		if i < len(path) && path[i] != '\\' {
			continue
		}
		info, err := os.Lstat(path[:i])
		if err != nil {
			return "", false // Opening the file will fail and explain why.
		}
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			continue
		}
		target, err := os.Readlink(path[:i])
		if err != nil || strings.HasPrefix(target, `\\?\Volume{`) {
			continue // Not a link, or a local disk mounted as a folder.
		}
		return linkTarget(path[:i], target) + path[i:], true
	}
	return "", false
}

// linkTarget returns the full path that a link's target stands for. The result
// may be a network path, which checkPath then refuses.
func linkTarget(link, target string) string {
	switch {
	case filepath.IsAbs(target):
		return target
	case strings.HasPrefix(target, `\`):
		return link[:2] + target
	}
	return filepath.Dir(link) + `\` + target
}
