package cmd

import (
	"fmt"
	"github.com/ddev/ddev/pkg/versionconstants"
	"maps"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dotenv"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

// DotEnvSetCmd implements the "ddev dotenv set" command
var DotEnvSetCmd = &cobra.Command{
	Use:         "set [file]",
	Annotations: map[string]string{NoDockerCommand: "true"},
	Short:       "Write values from the command line to a .env file",
	Long: `Create or update a .env file with values specified via long flags from the command line.
Flags in the format --env-key=value will be converted to environment variable names like ENV_KEY="value".
Provide the path relative to the project root when specifying the file.
See ` + versionconstants.DocsURL("users/configuration/environment-variables/") + ` for the file naming rules.`,
	Example: `ddev dotenv set .env --app-key=value
ddev dotenv set .ddev/.env.web --extra value --another-key "extra value"
ddev dotenv set .ddev/.env.redis --redis-tag 7-bookworm
ddev dotenv set .ddev/.env.web.myaddon --api-url=https://example.com
ddev dotenv set .ddev/.env.web.local --api-key=secret`,
	Args:    cobra.ExactArgs(1),
	Aliases: []string{"add"},
	FParseErrWhitelist: cobra.FParseErrWhitelist{
		UnknownFlags: true,
	},
	Run: func(cmd *cobra.Command, args []string) {
		app, err := ddevapp.GetActiveApp("")
		if err != nil {
			util.Failed(err.Error())
		}
		dotEnvSet(cmd, args[0], app)
	},
}

// DotEnvGlobalSetCmd implements the "ddev dotenv global set" command
var DotEnvGlobalSetCmd = &cobra.Command{
	Use:         "set [file]",
	Annotations: map[string]string{NoDockerCommand: "true"},
	Short:       "Write values from the command line to a global .env file",
	Long: `Create or update a global .env file, which applies to every project, with values specified via long flags from the command line.
Flags in the format --env-key=value will be converted to environment variable names like ENV_KEY="value".
Name the file as .ddev/<file>, the same way as in a project; it is written to the global DDEV directory.
See ` + versionconstants.DocsURL("users/configuration/environment-variables/") + ` for the file naming rules.`,
	Example: `ddev dotenv global set .ddev/.env.web --api-url=https://example.com
ddev dotenv global set .ddev/.env.db --extra value --another-key "extra value"
ddev dotenv global set .ddev/.env.web.local --api-key=secret`,
	Args:    cobra.ExactArgs(1),
	Aliases: []string{"add"},
	FParseErrWhitelist: cobra.FParseErrWhitelist{
		UnknownFlags: true,
	},
	Run: func(cmd *cobra.Command, args []string) {
		dotEnvSet(cmd, args[0], nil)
	},
}

// dotEnvSet writes the command's long flags to an env file, writing it in the
// global DDEV directory when app is nil.
func dotEnvSet(cmd *cobra.Command, arg string, app *ddevapp.DdevApp) {
	envFile := dotEnvFilePath(app, arg)

	envMap, envText, err := ddevapp.ReadProjectEnvFile(envFile)
	if err != nil && !os.IsNotExist(err) {
		util.Failed("Unable to read %s file: %v", envFile, err)
	}

	// Create a copy of the original envMap for comparison
	originalEnvMap := make(map[string]string, len(envMap))
	maps.Copy(originalEnvMap, envMap)

	// Get unknown flags and convert them to env variables
	envSlice, err := GetUnknownFlags(cmd)
	if err != nil {
		util.Failed("Error reading command flags: %v", err)
	}
	hasUnknownFlags := false
	changedEnvMap := make(map[string]string)
	for flag, value := range envSlice {
		if after, ok := strings.CutPrefix(flag, "--"); ok {
			envName := strings.ToUpper(strings.ReplaceAll(after, "-", "_"))
			envMap[envName] = value
			changedEnvMap[envName] = value
			hasUnknownFlags = true
		} else {
			util.Failed("The flag must be in long format, but received %s", flag)
		}
	}

	if !hasUnknownFlags {
		_ = cmd.Help()
		return
	}

	// Write only if there are changes
	if !reflect.DeepEqual(originalEnvMap, envMap) {
		if err := ddevapp.WriteProjectEnvFile(envFile, changedEnvMap, envText); err != nil {
			util.Failed("Error writing .env file: %v", err)
		}
		// Nothing in the global DDEV directory is mounted with Mutagen
		if app != nil {
			if err := app.MutagenSyncFlush(); err != nil {
				util.Failed("failed to app.MutagenSyncFlush: %v", err)
			}
		}
	}

	// Sort before output, since the map order is not deterministic
	rawResultKeys := make([]string, 0, len(changedEnvMap))
	for k := range changedEnvMap {
		rawResultKeys = append(rawResultKeys, k)
	}
	sort.Strings(rawResultKeys)
	// Prepare the friendly message with formatted environment variables
	var formattedVars []string
	for _, k := range rawResultKeys {
		formattedVars = append(formattedVars, fmt.Sprintf(`%s=%v`, k, dotenv.Quote(changedEnvMap[k])))
	}
	friendlyMsg := fmt.Sprintf("Updated %s with:\n\n%s", envFile, strings.Join(formattedVars, "\n"))
	output.UserOut.WithField("raw", changedEnvMap).Print(friendlyMsg)
}

func registerDotenvSetCmd() {
	DotEnvCmd.AddCommand(DotEnvSetCmd)
	DotEnvGlobalCmd.AddCommand(DotEnvGlobalSetCmd)
}
