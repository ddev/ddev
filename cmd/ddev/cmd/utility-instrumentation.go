package cmd

import (
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

// UtilityInstrumentationCmd implements the ddev utility instrumentation command
var UtilityInstrumentationCmd = &cobra.Command{
	Use:         "instrumentation [command]",
	Annotations: map[string]string{NoDockerCommand: "true"},
	Short:       "A collection of debugging commands for instrumentation",
	Run: func(cmd *cobra.Command, _ []string) {
		err := cmd.Usage()
		util.CheckErr(err)
	},
}

func registerUtilityInstrumentationCmd() {
	UtilityCmd.AddCommand(UtilityInstrumentationCmd)
}
