package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"jpipe/internal/client"
)

func newExecCmd() *cobra.Command {
	var timeoutSec int
	cmd := &cobra.Command{
		Use:   "exec <jumper>/<asset> '<cmd>'",
		Short: "Execute a shell-one-line command on an asset behind a bastion",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			jumper, asset, ok := strings.Cut(args[0], "/")
			if !ok || jumper == "" || asset == "" {
				return fmt.Errorf("first arg must be <jumper>/<asset>, got %q", args[0])
			}
			c := client.New(daemonURL())
			resp, err := c.Exec(client.ExecRequest{
				Jumper:     jumper,
				Asset:      asset,
				Cmd:        args[1],
				TimeoutSec: timeoutSec,
			})
			if err != nil {
				var re *client.RemoteError
				if errors.As(err, &re) {
					fmt.Fprintf(os.Stderr, "jpipe: error: %s: %s\n", re.Code, re.Detail)
					os.Exit(2)
				}
				return err
			}
			// Print stdout exactly. The server has already trimmed; preserve as-is.
			fmt.Print(resp.Stdout)
			if !strings.HasSuffix(resp.Stdout, "\n") && len(resp.Stdout) > 0 {
				fmt.Println()
			}
			if resp.ExitCode != 0 {
				os.Exit(resp.ExitCode)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&timeoutSec, "timeout", 0, "per-command timeout seconds (0 = daemon default)")
	return cmd
}

func daemonURL() string {
	if u := os.Getenv("JPIPE_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:9080"
}
