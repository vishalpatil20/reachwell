package review

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vishalpatil20/reachwell/internal/config"
)

// ResolveEditor finds the editor in order: $EDITOR, nano, vi via exec.LookPath.
func ResolveEditor() (string, []string, error) {
	if ed := strings.TrimSpace(os.Getenv("EDITOR")); ed != "" {
		parts := strings.Fields(ed)
		if len(parts) > 0 {
			if p, err := exec.LookPath(parts[0]); err == nil {
				return p, parts[1:], nil
			}
		}
	}
	for _, cand := range []string{"nano", "vi"} {
		if p, err := exec.LookPath(cand); err == nil {
			return p, nil, nil
		}
	}
	return "", nil, &config.RefusedError{Reason: "no editor found, set EDITOR"}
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
func BuildEditorCmd(filePath string) (*exec.Cmd, error) {
	bin, extra, err := ResolveEditor()
	if err != nil {
		return nil, err
	}
	args := append(extra, filePath)
	return exec.Command(bin, args...), nil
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

func ensureDir(dir string) string {
	if dir == "" {
		return filepath.Clean(".")
	}
	return dir
}
