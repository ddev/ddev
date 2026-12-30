package cmd

import (
	"slices"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/util"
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

// getServiceList returns the services from addServiceListFlag's flag. It fails on an empty name,
// as from an unset variable in a script, because no services means the whole project.
func getServiceList(cmd *cobra.Command) []string {
	services, _ := cmd.Flags().GetStringSlice("service")
	if cmd.Flags().Changed("service") && (len(services) == 0 || slices.Contains(services, "")) {
		util.Failed("--service needs a service name, for example --service=web")
	}
	return services
}
