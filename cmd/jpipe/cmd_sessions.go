package main

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"jpipe/internal/client"
)

func newSessionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sessions",
		Short: "List active sessions in the daemon",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.New(daemonURL())
			items, err := c.ListSessions()
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			defer w.Flush()
			fmt.Fprintln(w, "ID\tIDLE_SEC\tCMD_COUNT")
			for _, it := range items {
				fmt.Fprintf(w, "%s\t%d\t%d\n", it.ID, it.IdleSec, it.CmdCount)
			}
			return nil
		},
	}
}
