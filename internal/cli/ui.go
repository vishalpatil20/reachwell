package cli

import (
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/web"
)

func newUICmd(flags *rootFlags) *cobra.Command {
	var (
		addr   string
		noOpen bool
	)

	cmd := &cobra.Command{
		Use:   "ui",
		Short: "Start the local web studio on 127.0.0.1 for visual prospect, clip, and email management",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			srv := web.NewServer(cfg, st)
			url := "http://" + strings.TrimPrefix(addr, "http://")
			fmt.Printf("ui: listening on %s (press Ctrl+C to stop)\n", url)

			if !noOpen {
				go openBrowser(url)
			}
			return http.ListenAndServe(addr, srv)
		},
	}

	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:8787", "local listen address")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "do not automatically open the browser")
	return cmd
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", url)
	} else {
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
