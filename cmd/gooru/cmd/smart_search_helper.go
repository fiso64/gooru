package cmd

import (
	"os"

	"github.com/spf13/cobra"

	"gooru.local/internal/smartsearch"
	"gooru.local/internal/smartsearch/worker"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:    smartsearch.Command + " MODEL_DIR",
		Short:  "Runs the smart search model for the server.",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return worker.Serve(args[0], os.Stdin, os.Stdout)
		},
	})
}
