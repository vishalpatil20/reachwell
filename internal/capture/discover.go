// Package capture turns the manual evidence step into one command: find the two
// screenshots the operator already took, copy them into the data directory, ask
// the four facts only they can supply, then hand off to the clip preflight and
// render.
//
// It never takes a screenshot and never writes down what an assistant "said".
// The images and the list of rivals come from the operator because a clip that
// shows something they did not see is a lie with their name on it. What this
// package removes is the filing: remembering where the screenshots landed,
// copying them by hand, and re-running the whole command because one flag was
// wrong.
package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Candidate is one image file found on disk that could be one of the two
// evidence screenshots.
type Candidate struct {
	Path    string
	Name    string
	Dir     string
	Bytes   int64
	ModTime time.Time
	Width   int
	Height  int
}

// Dims returns "1920x1080", or "size unknown" when ffprobe could not read it.
func (c Candidate) Dims() string {
	if c.Width <= 0 || c.Height <= 0 {
		return "size unknown"
	}
	return fmt.Sprintf("%dx%d", c.Width, c.Height)
}

var shotExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true}

// SearchDirs returns the directories worth looking in, in search order, keeping
// only the ones that exist. extra comes from the command line and is searched
// first. skipDir is the tool's own screenshot directory: the copies made by an
// earlier capture must never come back as candidates.
func SearchDirs(home, xdgPictures, skipDir string, extra []string) []string {
	var (
		out  []string
		seen = map[string]bool{}
	)
	skip := ""
	if strings.TrimSpace(skipDir) != "" {
		if abs, err := filepath.Abs(skipDir); err == nil {
			skip = abs
		}
	}
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		abs, err := filepath.Abs(dir)
		if err != nil || abs == skip || seen[abs] {
			return
		}
		fi, err := os.Stat(abs)
		if err != nil || !fi.IsDir() {
			return
		}
		seen[abs] = true
		out = append(out, abs)
	}

	for _, dir := range extra {
		add(dir)
	}
	add(xdgPictures)
	if home != "" {
		add(filepath.Join(home, "Pictures", "Screenshots"))
		add(filepath.Join(home, "Pictures"))
		add(filepath.Join(home, "Screenshots"))
		add(filepath.Join(home, "Desktop"))
	}
	return out
}

// Discover lists image files directly inside dirs, newest first, up to limit.
// It also returns the directories it actually read so the caller can say where
// it looked. Subdirectories are not walked: a screenshot folder is flat.
func Discover(dirs []string, limit int) (found []Candidate, read []string) {
	if limit <= 0 {
		limit = 8
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		read = append(read, dir)
		for _, e := range entries {
			if e.IsDir() || !shotExts[strings.ToLower(filepath.Ext(e.Name()))] {
				continue
			}
			abs, err := filepath.Abs(filepath.Join(dir, e.Name()))
			if err != nil || seen[abs] {
				continue
			}
			fi, err := e.Info()
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			seen[abs] = true
			found = append(found, Candidate{
				Path:    abs,
				Name:    e.Name(),
				Dir:     dir,
				Bytes:   fi.Size(),
				ModTime: fi.ModTime(),
			})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].ModTime.Equal(found[j].ModTime) {
			return found[i].Path > found[j].Path
		}
		return found[i].ModTime.After(found[j].ModTime)
	})
	if len(found) > limit {
		found = found[:limit]
	}
	return found, read
}

// FormatSize renders a byte count the way a file manager does.
func FormatSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+(1<<10)-1)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
