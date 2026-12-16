package cmd

import (
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

var showHidden bool

// UtilityCmd is the top-level "ddev utility" command
var UtilityCmd = &cobra.Command{
	Use:         "utility [command]",
	Annotations: map[string]string{NoDockerCommand: "true"},
	Short:       "A collection of utility and debugging commands",
	Aliases:     []string{"ut", "d", "dbg", "debug"},
	Example: `ddev utility
ddev utility mutagen sync list
ddev ut mutagen sync list
ddev ut test
ddev utility --show-hidden`,
	Run: func(cmd *cobra.Command, _ []string) {
		if showHidden {
			// Show all commands including hidden ones
			for _, c := range cmd.Commands() {
				c.Hidden = false
			}
		}
		err := cmd.Usage()
		util.CheckErr(err)
	},
}

func registerUtilityCmd() {
	UtilityCmd.Flags().BoolVar(&showHidden, "show-hidden", false, "Show hidden developer/debugging commands")
	_ = UtilityCmd.RegisterFlagCompletionFunc("show-hidden", configCompletionFunc([]string{"true", "false"}))
	RootCmd.AddCommand(UtilityCmd)
}
