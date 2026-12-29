package review

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// EditorCommand returns the configured editor command ($EDITOR or notepad.exe).
func EditorCommand() string {
	if ed := strings.TrimSpace(os.Getenv("EDITOR")); ed != "" {
		return ed
	}
	return "notepad.exe"
}

// WriteDraftTempFile writes body to a temporary file inside dataDir and returns its path.
func WriteDraftTempFile(dataDir string, prospectID int64, body string) (string, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dataDir, fmt.Sprintf("draft-%d-*.txt", prospectID))
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.WriteString(body); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// BuildEditorCmd constructs the *exec.Cmd to edit filePath.
func BuildEditorCmd(filePath string) *exec.Cmd {
	ed := EditorCommand()
	parts := strings.Fields(ed)
	if len(parts) == 0 {
		return exec.Command("notepad.exe", filePath)
	}
	args := append(parts[1:], filePath)
	return exec.Command(parts[0], args...)
}

// ReadAndRemoveTempFile reads the edited draft body back and removes the temp file.
func ReadAndRemoveTempFile(path string) (string, error) {
	defer os.Remove(path)
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	body := strings.ReplaceAll(string(b), "\r\n", "\n")
	return strings.TrimSpace(body), nil
}

// TempFilePath ensures dataDir exists and returns a clean path.
func ensureDir(dir string) string {
	if dir == "" {
		return filepath.Clean(".")
	}
	return dir
}
