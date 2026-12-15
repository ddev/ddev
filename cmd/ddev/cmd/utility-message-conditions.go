package cmd

import (
	"github.com/ddev/ddev/pkg/config/remoteconfig"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/styles"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// UtilityMessageConditionsCmd implements the ddev utility message-conditions command
var UtilityMessageConditionsCmd = &cobra.Command{
	Use:         "message-conditions",
	Annotations: map[string]string{NoDockerCommand: "true"},
	Short:       "Show message conditions of this version of ddev",
	Run: func(_ *cobra.Command, _ []string) {
		conditions := remoteconfig.ListConditions()

		t := table.NewWriter()
		styles.SetGlobalTableStyle(t, false)

		t.AppendHeader(table.Row{"Condition", "Description"})

		for condition, description := range conditions {
			t.AppendRow(table.Row{condition, description})
		}

		t.SortBy([]table.SortBy{
			{Name: "Condition", Mode: table.Asc},
		})

		output.UserOut.WithField("raw", conditions).Print("Supported conditions for messages are:\n\n", t.Render())
	},
	Hidden: true,
}

func registerUtilityMessageConditionsCmd() {
	UtilityCmd.AddCommand(UtilityMessageConditionsCmd)
}
