package board

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"ilgampan/internal/db"
)

// MediaType tells how the page shows a file.
type MediaType string

// The media types. Send MediaOther only as a download: it includes HTML and
// SVG, which can contain scripts.
const (
	MediaImage MediaType = "image"
	MediaVideo MediaType = "video"
	MediaAudio MediaType = "audio"
	MediaOther MediaType = "other"
)

// mediaTypes is the contract's fixed table. Go's mime package isn't used
// because it reads the Windows registry, which differs between PCs.
var mediaTypes = map[string]struct {
	media MediaType
	mime  string
}{
	".png":  {MediaImage, "image/png"},
	".jpg":  {MediaImage, "image/jpeg"},
	".jpeg": {MediaImage, "image/jpeg"},
	".gif":  {MediaImage, "image/gif"},
	".webp": {MediaImage, "image/webp"},
	".avif": {MediaImage, "image/avif"},
	".mp4":  {MediaVideo, "video/mp4"},
	".webm": {MediaVideo, "video/webm"},
	".mov":  {MediaVideo, "video/quicktime"},
	".wav":  {MediaAudio, "audio/wav"},
	".mp3":  {MediaAudio, "audio/mpeg"},
	".ogg":  {MediaAudio, "audio/ogg"},
	".flac": {MediaAudio, "audio/flac"},
	".m4a":  {MediaAudio, "audio/mp4"},
}

func mediaTypeOf(ext string) (MediaType, string) {
	if t, ok := mediaTypes[ext]; ok {
		return t.media, t.mime
	}
	return MediaOther, "application/octet-stream"
}

// Attachment is the record of a media file, with what the layers need to show
// it. MimeType always comes from the contract's table.
type Attachment struct {
	db.Attachment
	MediaType MediaType
}

func newAttachment(a db.Attachment) Attachment {
	media, mime := mediaTypeOf(a.Ext)
	a.MimeType = mime
	return Attachment{Attachment: a, MediaType: media}
}

// StoredName is the file's name in the media folder of its issue, such as
// "108.wav".
func (a Attachment) StoredName() string { return storedName(a.Attachment) }

func storedName(a db.Attachment) string {
	return strconv.FormatInt(a.ID, 10) + a.Ext
}

// storedPath is the file's path inside the media root.
func storedPath(a db.Attachment) string {
	return filepath.Join(folderName(a.ProjectSlug, a.IssueNumber), storedName(a))
}

func folderName(projectSlug string, issueNumber int64) string {
	return filepath.Join(projectSlug, strconv.FormatInt(issueNumber, 10))
}

func legacyFolderName(issueID int64) string { return strconv.FormatInt(issueID, 10) }

// Names that the board gives to files and folders. Clean-up touches nothing else.
var (
	tempPattern       = regexp.MustCompile(`^upload-[A-Z2-7]{26,}\.tmp$`)
	slugFolderPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	folderPattern     = regexp.MustCompile(`^[1-9][0-9]*$`)
	storedPattern     = regexp.MustCompile(`^[1-9][0-9]*(\.[a-z0-9]{1,16})?$`)
	extPattern        = regexp.MustCompile(`^\.[a-z0-9]{1,16}$`)
)

// filename checks an original file name and returns its name for display and its
// extension for storage. The extension is empty if it isn't plain letters and
// digits.
func (c *checker) filename(name string) (display, ext string) {
	if !c.valid(name, "file name") {
		return "", ""
	}
	// Browsers and other programs may send either kind of slash.
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	c.length(name, "file name", maxFilename)
	if name == "" {
		name = "file"
	}
	ext = strings.ToLower(filepath.Ext(name))
	if !extPattern.MatchString(ext) {
		ext = ""
	}
	return name, ext
}
