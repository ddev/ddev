package cmd

import (
	"github.com/ddev/ddev/pkg/amplitude"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

// UtilityInstrumentationCleanCmd implements the ddev utility instrumentation clean command
var UtilityInstrumentationCleanCmd = &cobra.Command{
	Use:         "clean",
	Annotations: map[string]string{NoDockerCommand: "true"},
	Short:       "Removes usage statistics from the local cache",
	Run: func(_ *cobra.Command, _ []string) {
		amplitude.Clean()

		util.Success("Usage statistics deleted.")
	},
}

func registerUtilityInstrumentationCleanCmd() {
	UtilityInstrumentationCmd.AddCommand(UtilityInstrumentationCleanCmd)
}
