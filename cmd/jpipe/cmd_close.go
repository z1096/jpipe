package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"jpipe/internal/client"
)

func newCloseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "close <jumper>/<asset>",
		Short: "Force-close a session by id",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.New(daemonURL())
			if err := c.CloseSession(args[0]); err != nil {
				return err
			}
			fmt.Println("closed:", args[0])
			return nil
		},
	}
}
