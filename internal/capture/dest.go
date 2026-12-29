package capture

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The two screenshots an evidence row needs.
const (
	KindAI   = "ai"
	KindPage = "page"
)

// DestName returns the file name a screenshot is copied to inside the data
// directory: 12-ai-2026-12-29.png. The capture date is part of the name so a
// re-capture on a later day writes a new file instead of overwriting the proof
// the earlier clip was rendered from.
func DestName(prospectID int64, kind, capturedDate, srcPath string) string {
	ext := strings.ToLower(filepath.Ext(srcPath))
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	return fmt.Sprintf("%d-%s-%s%s", prospectID, kind, capturedDate, ext)
}

// CopyShot copies src into destDir and returns the absolute destination path.
// The copy is what the evidence row points at, so the original can be deleted
// from ~/Pictures afterwards without breaking the clip.
func CopyShot(src, destDir string, prospectID int64, kind, capturedDate string) (string, error) {
	srcAbs, err := filepath.Abs(strings.TrimSpace(src))
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(srcAbs)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", srcAbs, err)
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", srcAbs)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(destDir, DestName(prospectID, kind, capturedDate, srcAbs))
	if dst == srcAbs {
		return dst, nil
	}

	in, err := os.Open(srcAbs)
	if err != nil {
		return "", err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	written, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		os.Remove(tmp)
		return "", copyErr
	}
	if closeErr != nil {
		os.Remove(tmp)
		return "", closeErr
	}
	if written != fi.Size() {
		os.Remove(tmp)
		return "", fmt.Errorf("copied %d of %d bytes to %s", written, fi.Size(), dst)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dst, nil
}
