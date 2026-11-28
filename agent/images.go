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

// CheckImage validates an image file before it is attached.
func CheckImage(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.IsDir() {
		return fmt.Errorf("%s is a folder", filepath.Base(path))
	}
	if st.Size() > MaxImageBytes {
		return fmt.Errorf("%s is larger than 5 MB", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := f.Read(head)
	_, err = ImageType(path, head[:n])
	return err
}
