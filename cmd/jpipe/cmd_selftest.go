package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"jpipe/internal/client"
)

func newSelftestCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "selftest <jumper>/<asset>",
		Short: "Run a sequence of smoke commands against a real asset (requires daemon up)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jumper, asset, ok := strings.Cut(args[0], "/")
			if !ok || jumper == "" || asset == "" {
				return fmt.Errorf("arg must be <jumper>/<asset>")
			}
			c := client.New(daemonURL())

			cases := []struct {
				name string
				cmd  string
				want string
			}{
				{"echo", "echo jpipe_smoke_ok", "jpipe_smoke_ok"},
				{"hostname", "hostname", ""},
				{"date", "date -u +%Y-%m-%dT%H:%M:%SZ", "T"},
				{"pwd", "pwd", "/"},
				{"exit_nonzero", "false", ""},
			}

			for i, tc := range cases {
				start := time.Now()
				resp, err := c.Exec(client.ExecRequest{Jumper: jumper, Asset: asset, Cmd: tc.cmd, TimeoutSec: 10})
				dur := time.Since(start)
				if err != nil {
					return fmt.Errorf("[%d/%s] error: %w", i+1, tc.name, err)
				}
				wantExit := 0
				if tc.name == "exit_nonzero" {
					wantExit = 1
				}
				if resp.ExitCode != wantExit {
					return fmt.Errorf("[%d/%s] unexpected exit code: got %d want %d", i+1, tc.name, resp.ExitCode, wantExit)
				}
				if tc.want != "" && !strings.Contains(resp.Stdout, tc.want) {
					return errors.New(fmt.Sprintf("[%d/%s] missing %q in stdout: %q", i+1, tc.name, tc.want, resp.Stdout))
				}
				fmt.Printf("[%d/%s] ok (%v, reused=%v)\n", i+1, tc.name, dur, resp.SessionReused)
			}
			fmt.Println("selftest: all passed")
			return nil
		},
	}
}
