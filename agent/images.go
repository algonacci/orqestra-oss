package agent

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// MaxImageBytes is the largest image sent to an agent (Claude rejects
// images over 5 MB).
const MaxImageBytes = 5 << 20

var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// ImageType returns the media type of an image file from its content,
// accepting only PNG, JPEG, GIF and WebP.
func ImageType(path string, b []byte) (string, error) {
	mt := http.DetectContentType(b)
	if mt == "application/octet-stream" || mt == "text/plain; charset=utf-8" {
		mt = imageTypes[strings.ToLower(filepath.Ext(path))]
	}
	for _, ok := range imageTypes {
		if mt == ok {
			return mt, nil
		}
	}
	return "", fmt.Errorf("%s is not a PNG, JPEG, GIF or WebP image", filepath.Base(path))
}

// ImageExt reports whether path ends in an image extension. Attachments
// stored by Orqestra always do when they are images (attach.go).
func ImageExt(path string) bool {
	_, ok := imageTypes[strings.ToLower(filepath.Ext(path))]
	return ok
}

// ExtOf returns the file extension for an image media type.
func ExtOf(mediaType string) string {
	for ext, mt := range imageTypes {
		if mt == mediaType && ext != ".jpeg" {
			return ext
		}
	}
	return ""
}

// MaxDocBytes is the largest non-image file attached; documents go to the
// agent as paths it reads itself.
const MaxDocBytes = 25 << 20

// CheckAttachment validates a file before it is attached and reports
// whether it goes to the agent as an image (else as a document path).
func CheckAttachment(path string) (image bool, err error) {
	st, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if st.IsDir() {
		return false, fmt.Errorf("%s is a folder", filepath.Base(path))
	}
	image = IsImage(path)
	switch {
	case image && st.Size() > MaxImageBytes:
		return false, fmt.Errorf("%s is larger than 5 MB", filepath.Base(path))
	case !image && st.Size() > MaxDocBytes:
		return false, fmt.Errorf("%s is larger than 25 MB", filepath.Base(path))
	}
	return image, nil
}

// IsImage reports whether the file's content is a PNG, JPEG, GIF or WebP.
func IsImage(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := f.Read(head)
	_, err = ImageType(path, head[:n])
	return err == nil
}
