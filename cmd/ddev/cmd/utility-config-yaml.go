package cmd

import (
	"reflect"
	"strings"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v4"
)

var fullYAMLOutput bool
var omitKeys string

// UtilityConfigYamlCmd implements the ddev utility configyaml command
var UtilityConfigYamlCmd = &cobra.Command{
	ValidArgsFunction: ddevapp.GetProjectNamesFunc("all", 1),
	Use:               "configyaml [project]",
	Annotations:       map[string]string{NoDockerCommand: "true"},
	Short:             "Prints the project config.*.yaml usage",
	Example:           "ddev utility configyaml, ddev utility configyaml <projectname>, ddev utility configyaml --full-yaml, ddev utility configyaml --omit-keys=web_environment",
	Run: func(_ *cobra.Command, args []string) {
		projectName := ""

		if len(args) > 1 {
			util.Failed("This command only takes one optional argument: project-name")
		}

		if len(args) == 1 {
			projectName = args[0]
		}

		app, err := ddevapp.GetActiveApp(projectName)
		if err != nil {
			util.Failed("Failed to get active project: %v", err)
		}
		// Get fresh version of app so we don't recreate it
		app, err = ddevapp.NewApp(app.AppRoot, false)
		if err != nil {
			util.Failed("NewApp() failed: %v", err)
		}

		configFiles, err := app.ReadConfig(true)
		if err != nil {
			util.Error("failed reading config for project %s: %v", app.Name, err)
		}
		output.UserErr.Printf("These config files were loaded for project %s: %v", app.Name, configFiles)

		// Parse omit keys
		var omitKeyList []string
		omitKeyMap := make(map[string]bool)
		if omitKeys != "" {
			omitKeyList = strings.Split(omitKeys, ",")
			for _, key := range omitKeyList {
				omitKeyMap[strings.TrimSpace(key)] = true
			}
		}

		showGlobalHooks := len(app.GlobalHooks) > 0 && !app.SkipGlobalHooks && !omitKeyMap["hooks"]

		if fullYAMLOutput {
			// Output complete processed YAML configuration
			configYAML, err := app.GetProcessedProjectConfigYAML(omitKeyList...)
			if err != nil {
				util.Failed("Failed to get processed project configuration YAML: %v", err)
			}
			output.UserOut.Printf("# Complete processed project configuration:\n%s", string(configYAML))
			// Commented out so the output stays loadable as a project config.
			if showGlobalHooks {
				globalYAML, err := yaml.Marshal(map[string]any{"hooks": app.GlobalHooks})
				if err != nil {
					util.Failed("Failed to marshal global hooks: %v", err)
				}
				output.UserOut.Printf("# Global hooks (from global_config.yaml):\n# %s", strings.ReplaceAll(strings.TrimSpace(string(globalYAML)), "\n", "\n# "))
			}
		} else {
			// strategy from https://stackoverflow.com/a/47457022/215713
			fields := reflect.TypeFor[ddevapp.DdevApp]()
			values := reflect.ValueOf(*app)

			num := fields.NumField()

			for i := range num {
				field := fields.Field(i)
				v := values.Field(i)

				yaml := field.Tag.Get("yaml")
				key := strings.Split(yaml, ",")
				if v.CanInterface() && key[0] != "-" && !isZero(v) && !omitKeyMap[key[0]] {
					output.UserOut.Printf("%s: %v", key[0], v)
				}
			}
			if showGlobalHooks {
				output.UserOut.Printf("global hooks (from global_config.yaml): %v", app.GlobalHooks)
			}
		}

	},
}

// isZero() takes a reflect value and determines whether it's zero/nil
//
//	from https://stackoverflow.com/a/23555352/215713
//
// When this needs to get promoted for other uses it should be promoted.
func isZero(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Func, reflect.Map, reflect.Slice:
		return v.IsNil()
	case reflect.Array:
		z := true
		for i := 0; i < v.Len(); i++ {
			z = z && isZero(v.Index(i))
		}
		return z
	case reflect.Struct:
		z := true
		for _, field := range v.Fields() {
			z = z && isZero(field)
		}
		return z
	}
	// Compare other types directly:
	z := reflect.Zero(v.Type())
	return v.Interface() == z.Interface()
}

func registerUtilityConfigYamlCmd() {
	UtilityConfigYamlCmd.Flags().BoolVar(&fullYAMLOutput, "full-yaml", false, "Output complete processed YAML configuration instead of individual fields")
	UtilityConfigYamlCmd.Flags().StringVar(&omitKeys, "omit-keys", "", "Comma-separated list of keys to omit from output (e.g., web_environment)")
	UtilityCmd.AddCommand(UtilityConfigYamlCmd)
}
