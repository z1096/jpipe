// jpipe is the main binary. It wires cobra subcommands and dispatches
// based on argv[1].
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// Version / Date are set by -ldflags at build time. See Makefile.
var (
	Version = "dev"
	Date    = "unknown"
)

func main() {
	root := &cobra.Command{
		Use:           "jpipe",
		Short:         "Wrap a JumpServer-style SSH bastion as a local HTTP API",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       Version + " (" + Date + ")",
	}
	root.AddCommand(
		newServeCmd(),
		newExecCmd(),
		newSessionsCmd(),
		newCloseCmd(),
		newPingCmd(),
		newSelftestCmd(),
	)
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "jpipe: error:", err)
		os.Exit(2)
	}
}
