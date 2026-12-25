/*
Copyright © 2025 Your Name
*/
package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"gooru.local/types"
)

var renametagMerge bool

// renametagCmd represents the renametag command
var renametagCmd = &cobra.Command{
	Use:   "renametag <old_name> <new_name>",
	Short: "Renames a tag across the entire database.",
	Long: `Renames an existing tag to a new name everywhere it is used.

This operation is atomic. It will fail if the old tag name is not found, or if
the new tag name already exists. With --merge, files with the old tag get the
existing one instead. That cannot be undone.

Example:
  gooru renametag "project:alpha" "project:beta"
  gooru renametag draft final
  gooru renametag --merge kitty cat`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		oldName := args[0]
		newName := args[1]

		rename := svc.RenameTag
		if renametagMerge {
			rename = svc.MergeTag
		}
		err := rename(oldName, newName)
		if errors.Is(err, types.ErrTagExists) {
			return fmt.Errorf("%w; use --merge to merge '%s' into it", err, oldName)
		}
		if err != nil {
			return err // The service layer error is user-friendly enough
		}

		fmt.Printf("Renamed tag '%s' to '%s'.\n", oldName, newName)
		return nil
	},
}

func init() {
	renametagCmd.Flags().BoolVar(&renametagMerge, "merge", false, "Merge into the new tag if it already exists")
	rootCmd.AddCommand(renametagCmd)
}
