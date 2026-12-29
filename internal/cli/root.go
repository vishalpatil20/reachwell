package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
)

var (
	version   = "0.2.0"
	commit    = "dev"
	buildDate = "unknown"
)

type usageError struct {
	err error
}

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

func newUsageError(format string, args ...any) error {
	return &usageError{err: fmt.Errorf(format, args...)}
}

func newRefusedError(format string, args ...any) error {
	return &config.RefusedError{Reason: fmt.Sprintf(format, args...)}
}

type rootFlags struct {
	configPath string
	jsonOutput bool
}

// Execute builds the root command and runs it, translating errors to the
// documented exit codes (0 success, 1 refused/error, 2 usage error).
func Execute() {
	cmd := NewRootCmd()
	if err := cmd.Execute(); err != nil {
		var uerr *usageError
		if errors.As(err, &uerr) {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(2)
		}
		var rerr *config.RefusedError
		if errors.As(err, &rerr) {
			fmt.Fprintln(os.Stdout, rerr.Error())
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}

// NewRootCmd constructs the cobra command tree.
func NewRootCmd() *cobra.Command {
	flags := &rootFlags{}

	root := &cobra.Command{
		Use:           config.AppName(),
		Short:         "One-person cold outreach pipeline with grounded writing, clips, and mandatory human review",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       fmt.Sprintf("%s %s %s %s", config.AppName(), version, commit, buildDate),
	}
	root.SetVersionTemplate("{{.Version}}\n")

	root.PersistentFlags().StringVar(&flags.configPath, "config", config.DefaultConfigPath(), "path to config.toml")
	root.PersistentFlags().BoolVar(&flags.jsonOutput, "json", false, "machine readable output")

	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return &usageError{err: err}
	})

	root.AddCommand(
		newInitCmd(flags),
		newDoctorCmd(flags),
		newStatusCmd(flags),
		newFindCmd(flags),
		newEnrichCmd(flags),
		newVerifyCmd(flags),
		newEvidenceCmd(flags),
		newCaptureCmd(flags),
		newWriteCmd(flags),
		newClipCmd(flags),
		newReviewCmd(flags),
		newSendCmd(flags),
		newTrackCmd(flags),
		newContactsCmd(flags),
		newSuppressCmd(flags),
		newUICmd(flags),
	)

	return root
}

func loadConfigAndStore(flags *rootFlags) (*config.Config, *store.Store, error) {
	cfg, _, err := config.Load(flags.configPath, os.Stderr)
	if err != nil {
		return nil, nil, err
	}
	st, err := store.Open(cfg.DBPath, cfg.Location())
	if err != nil {
		return nil, nil, err
	}
	return cfg, st, nil
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
