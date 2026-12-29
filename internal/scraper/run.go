package scraper

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// RunConfig defines the parameters for a single scraper invocation.
type RunConfig struct {
	BinaryPath  string
	RunDir      string
	QueriesPath string
	ResultsPath string
	Depth       int
	Concurrency int
}

// BuildArgs returns the exact argv slice passed to exec.CommandContext.
// Element 0 is the binary path; elements 1..N are the arguments.
func BuildArgs(cfg RunConfig) []string {
	return []string{
		cfg.BinaryPath,
		"-input", cfg.QueriesPath,
		"-json",
		"-results", cfg.ResultsPath,
		"-depth", strconv.Itoa(cfg.Depth),
		"-c", strconv.Itoa(cfg.Concurrency),
		"-lang", "en",
		"-exit-on-inactivity", "3m",
	}
}

// Run executes the scraper binary in cfg.RunDir, streaming stderr to both
// <RunDir>/stderr.log and stderrOut (if non-nil). On non-zero exit with no
// results file, it returns an error containing the last 20 lines of stderr.log.
func Run(ctx context.Context, cfg RunConfig, stderrOut io.Writer) error {
	if err := os.MkdirAll(cfg.RunDir, 0o755); err != nil {
		return fmt.Errorf("create run dir: %w", err)
	}
	stderrPath := filepath.Join(cfg.RunDir, "stderr.log")
	stderrFile, err := os.Create(stderrPath)
	if err != nil {
		return fmt.Errorf("create stderr log: %w", err)
	}
	defer stderrFile.Close()

	argv := BuildArgs(cfg)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = cfg.RunDir
	if stderrOut != nil {
		cmd.Stderr = io.MultiWriter(stderrFile, stderrOut)
	} else {
		cmd.Stderr = stderrFile
	}

	runErr := cmd.Run()
	_ = stderrFile.Sync()
	if runErr != nil {
		if _, statErr := os.Stat(cfg.ResultsPath); statErr != nil {
			tail := tailLines(stderrPath, 20)
			if tail != "" {
				return fmt.Errorf("scraper failed (%v):\n%s", runErr, tail)
			}
			return fmt.Errorf("scraper failed: %w", runErr)
		}
		return fmt.Errorf("scraper exited with error (partial results exist): %w", runErr)
	}
	return nil
}

func tailLines(path string, maxLines int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if len(lines) > maxLines {
			lines = lines[len(lines)-maxLines:]
		}
	}
	return strings.Join(lines, "\n")
}
