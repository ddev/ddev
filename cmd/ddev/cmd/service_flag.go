package cmd

import (
	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/spf13/cobra"
)

// addServiceFlag adds a --service flag that takes one service.
func addServiceFlag(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&serviceType, "service", "s", "web", "Defines the service to use. [e.g. web, db]")
	_ = cmd.RegisterFlagCompletionFunc("service", ddevapp.GetServiceNamesFunc(true))
}

// addServiceListFlag adds a --service flag that takes a list. Add the flags it excludes first.
func addServiceListFlag(cmd *cobra.Command, value []string, verb string, existingOnly bool) {
	cmd.Flags().StringSliceP("service", "s", value, verb+" only these comma-separated services")
	serviceNames := ddevapp.GetServiceNamesFunc(existingOnly)
	_ = cmd.RegisterFlagCompletionFunc("service", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		names, _ := serviceNames(cmd, args, toComplete)
		return configCompletionFuncWithCommas(names)(cmd, args, toComplete)
	})
	for _, name := range []string{"all", "profiles", "reset-database", "seed-snapshot", "remove-data", "snapshot", "unlist"} {
		if cmd.Flags().Lookup(name) != nil {
			cmd.MarkFlagsMutuallyExclusive("service", name)
		}
	}
}
