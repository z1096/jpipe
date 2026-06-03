package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"jpipe/internal/client"
)

func newPingCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ping",
		Short: "Health-check the daemon",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.New(daemonURL())
			if err := c.Ping(); err != nil {
				return err
			}
			fmt.Println("ok")
			return nil
		},
	}
}
