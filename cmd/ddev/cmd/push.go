package cmd

import (
	"fmt"
	"strings"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

// PushCmd represents the `ddev push` command.
var PushCmd = &cobra.Command{
	Use:   "push",
	Short: "push files and database using a configured provider plugin.",
	Long: `push files and database using a configured provider plugin.
	Running push will connect to the configured provider and export and upload the
	database and/or files. It is very useful for pushing to non-production
	environments, but should rarely be used to push to production.`,
	Example: `ddev push upsun
ddev push pantheon -y
ddev push upsun --skip-files -y
ddev push acquia --skip-db -y
ddev push upsun --environment="PLATFORM_ENVIRONMENT=main,UPSUN_CLI_TOKEN=abcdeyourtoken"
ddev push pantheon --environment="DDEV_PANTHEON_ENVIRONMENT=dev,TERMINUS_MACHINE_TOKEN=abcdeyourtoken"
ddev push lagoon --environment="LAGOON_PROJECT=your-project,LAGOON_ENVIRONMENT=main"
ddev push drupito --environment="DRUPITO_SITE=your_site"
`,
	Args: cobra.ExactArgs(1),
	PreRun: func(_ *cobra.Command, _ []string) {
		dockerutil.EnsureDdevNetwork()
	},
}

// appPush does the work of push
func appPush(providerType string, app *ddevapp.DdevApp, skipConfirmation bool, skipImportArg bool, skipDBArg bool, skipFilesArg bool, env string) {
	provider, err := app.GetProvider(providerType)
	if err != nil {
		util.Failed("Failed to get provider: %v", err)
	}

	if env != "" {
		// Add or override the command-line provided environment variables
		envVars := strings.SplitSeq(env, ",")
		for v := range envVars {
			split := strings.Split(v, "=")
			if len(split) != 2 {
				util.Failed("Unable to parse environment variable setting: %v", v)
			}
			provider.EnvironmentVariables[split[0]] = split[1]
		}
	}

	// If we're not performing the import step, we won't be deleting the existing db or files.
	if !skipConfirmation && !skipImportArg && globalconfig.IsInteractive() {
		// Only warn the user about relevant risks.
		var message string
		if skipDBArg && skipFilesArg {
			util.Warning("Both database and files import steps skipped.")
			return
		} else if !skipDBArg && skipFilesArg {
			message = "database"
		} else if !skipFilesArg && skipDBArg {
			message = "files"
		} else {
			message = "database and files"
		}

		targetInfo := provider.GetInfo()
		if targetInfo != "" {
			util.Warning("You're about to push your local %s to %s\nand replace it with your local project's %s.\nThis is normally a very dangerous operation.", message, targetInfo, message)
		} else {
			util.Warning("You're about to push your local %s to your upstream production\nand replace it with your local project's %s.\nThis is normally a very dangerous operation.", message, message)
		}
		if !util.ConfirmTo("Would you like to continue (not recommended)?", false) {
			util.Failed("Push cancelled")
		}
	}

	if err := app.Push(provider, skipDBArg, skipFilesArg); err != nil {
		util.Failed("push failed: %v", err)
	}

	util.Success("Push succeeded.")
}

func registerPushCmd() {
	RootCmd.AddCommand(PushCmd)
}

// addPushProviderSubcommands adds a `ddev push <provider>` subcommand for
// each provider valid in the active project, if any.
func addPushProviderSubcommands(appRoot string, appRootErr error) {
	if appRootErr != nil {
		return
	}

	app := &ddevapp.DdevApp{AppRoot: appRoot}
	pList, err := app.GetValidProviders()
	if err != nil {
		return
	}
	for _, p := range pList {
		subCommandName := p
		subCommand := &cobra.Command{
			Use:   subCommandName,
			Short: fmt.Sprintf("push with %s", subCommandName),
			Example: fmt.Sprintf(`ddev push %s
ddev push %s -y
ddev push %s --skip-files -y`, subCommandName, subCommandName, subCommandName),
			Args: cobra.ExactArgs(0),
			Run: func(cmd *cobra.Command, _ []string) {
				app, err := ddevapp.GetActiveApp("")
				if err != nil {
					util.Failed("push failed: %v", err)
				}
				if err = app.StartAppIfNotRunning(); err != nil {
					util.Failed("Failed to start app %s: %v", app.Name, err)
				}
				providerName := subCommandName
				p, err := app.GetProvider(subCommandName)
				if err != nil {
					util.Failed("No provider `%s' is provisioned in %s: %v", providerName, app.GetConfigPath("providers"), err)
				}
				app.ProviderInstance = p

				flags := map[string]bool{"skip-confirmation": false, "skip-db": false, "skip-files": false, "skip-import": false}
				for f := range flags {
					flags[f], err = cmd.Flags().GetBool(f)
					if err != nil {
						util.Failed("Failed to get flag %s: %v", f, err)
					}
				}
				environment, _ := cmd.Flags().GetString("environment")

				appPush(providerName, app, flags["skip-confirmation"], flags["skip-import"], flags["skip-db"], flags["skip-files"], environment)
			},
		}
		// Mark custom command
		if !ddevapp.IsBundledCustomProvider(subCommandName) {
			if subCommand.Annotations == nil {
				subCommand.Annotations = map[string]string{}
			}
			subCommand.Annotations[CustomCommand] = "true"
		}
		PushCmd.AddCommand(subCommand)
		subCommand.Flags().BoolP("skip-confirmation", "y", false, "Skip confirmation step")
		subCommand.Flags().Bool("skip-db", false, "Skip pushing database archive")
		subCommand.Flags().Bool("skip-files", false, "Skip pushing file archive")
		subCommand.Flags().Bool("skip-import", false, "Downloads file and/or database archives, but does not import them")
		// This flag is irrelevant for push
		_ = subCommand.Flags().MarkHidden("skip-import")
		subCommand.Flags().String("environment", "", "Add/override environment variables during pull. Commas and equals are not allowed in the names or values.")
	}
}
