package cmd

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// getRequestedProjects will collect and return the requested projects from command line arguments and flags.
func getRequestedProjects(names []string, all bool) ([]*ddevapp.DdevApp, error) {
	return getRequestedProjectsExtended(names, all, false)
}

// getRequestedProjectsExtended will collect and return the requested projects from command line arguments and flags.
// If withNonExisting is true, it will return project stubs even if they don't exist.
func getRequestedProjectsExtended(names []string, all bool, withNonExisting bool) ([]*ddevapp.DdevApp, error) {
	requestedProjects := make([]*ddevapp.DdevApp, 0)

	// If no project is specified, return the current project
	if len(names) == 0 && !all {
		project, err := ddevapp.GetActiveApp("")
		if err != nil {
			return nil, err
		}

		return append(requestedProjects, project), nil
	}

	allProjects, err := ddevapp.GetProjects(false)
	if err != nil {
		return nil, err
	}

	// If all projects are requested, return here
	if all {
		for _, project := range allProjects {
			err = project.ValidateConfig()
			if err != nil {
				return nil, err
			}
		}

		return allProjects, nil
	}

	// Convert all projects slice into map indexed by project name to prevent duplication
	allProjectMap := map[string]*ddevapp.DdevApp{}
	for _, project := range allProjects {
		allProjectMap[project.Name] = project
	}

	// Select requested projects
	requestedProjectsMap := map[string]*ddevapp.DdevApp{}
	for _, name := range names {
		var exists bool
		// If the requested project name is found in the Docker map, OK
		// If not, if we find it in the global project list, (if it has approot)
		// Otherwise, error.
		if requestedProjectsMap[name], exists = allProjectMap[name]; !exists {
			p := globalconfig.GetProject(name)
			if p != nil && p.AppRoot != "" {
				requestedProjectsMap[name] = &ddevapp.DdevApp{Name: name, AppRoot: p.AppRoot}
			} else if withNonExisting {
				requestedProjectsMap[name] = &ddevapp.DdevApp{Name: name}
			} else {
				return nil, fmt.Errorf("could not find requested project '%s', you may need to use \"ddev start\" to add it to the project catalog", name)
			}
		}
	}

	// Convert map back to slice
	for _, project := range requestedProjectsMap {
		err = project.ValidateConfig()
		if err != nil {
			return nil, err
		}

		requestedProjects = append(requestedProjects, project)
	}

	return requestedProjects, nil
}

// GetUnknownFlags returns a map of unknown flags (short and long) passed to cmd and their values.
// If there is no value passed to the flag, it will be an empty string.
// Works only with this config in Cobra: FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true}
// If Cobra implements handling of unknown flags, this function can be removed/refactored.
// See https://github.com/spf13/cobra/issues/739
func GetUnknownFlags(cmd *cobra.Command) (map[string]string, error) {
	unknownFlags := make(map[string]string)
	if len(os.Args) < 1 {
		return unknownFlags, nil
	}

	// Known flags tracking
	knownFlags := make(map[string]bool)
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		knownFlags["--"+f.Name] = true
		if f.Shorthand != "" {
			knownFlags["-"+f.Shorthand] = true
		}
	})
	// Match only:
	// 1. short lowercase flags, such as `-a`
	// 2. short lowercase flags with a value, such as `-a=anything`
	// 3. long lowercase flags, such as `--flag-123-name`
	// 4. long lowercase flags with a value, such as `--flag-123-name=anything`
	flagRegex := regexp.MustCompile(`^-[a-z]$|^-[a-z]=.*|^--[a-z][a-z0-9-]*$|^--[a-z][a-z0-9-]*=.*`)

	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		arg := args[i]
		// Skip if the value is a known flag
		if knownFlags[arg] {
			continue
		}

		if !flagRegex.MatchString(arg) {
			// Fail if the value is not a valid flag
			if strings.HasPrefix(arg, "-") {
				return unknownFlags, fmt.Errorf("the flag must consist of lowercase letters, numbers, and hyphens, and it must start with a letter, but received %s", arg)
			}
			// Skip if the value is not a flag, but an argument
			continue
		}

		// Handle `--flag=value` or `-f=value` case
		if strings.Contains(arg, "=") {
			parts := strings.SplitN(arg, "=", 2)
			unknownFlags[parts[0]] = parts[1]
		} else if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			// Handle `--flag value` or `-f value` case
			unknownFlags[arg] = args[i+1]
			i++ // Skip the value
		} else {
			// Handle flags without value
			unknownFlags[arg] = ""
		}
	}
	return unknownFlags, nil
}

// prettyCmd formats the Docker command to be more readable.
func prettyCmd(cmd []string) string {
	out := make([]string, len(cmd))
	for i, arg := range cmd {
		if strings.Contains(arg, " ") {
			out[i] = `"` + strings.ReplaceAll(arg, `"`, `\"`) + `"`
		} else {
			out[i] = arg
		}
	}
	return strings.Join(out, " ")
}

// parseEnvironmentFlag reads the --environment flag of ddev pull and push.
// The error names the first entry that isn't NAME=value.
func parseEnvironmentFlag(env string) (map[string]string, error) {
	envVars := map[string]string{}
	if env == "" {
		return envVars, nil
	}
	for v := range strings.SplitSeq(env, ",") {
		split := strings.Split(v, "=")
		if len(split) != 2 {
			return nil, errors.New(v)
		}
		envVars[split[0]] = split[1]
	}
	return envVars, nil
}

// setWebEnvironment returns the web_environment entries --web-environment sets.
func setWebEnvironment(value string) []string {
	env := strings.TrimSpace(value)
	if env == "" || env == `""` || env == `''` {
		return []string{}
	}
	return strings.Split(env, ",")
}

// addWebEnvironment returns existing with the entries --web-environment-add
// adds, without duplicate entries, sorted.
func addWebEnvironment(existing []string, value string) []string {
	env := strings.TrimSpace(value)
	if env == "" {
		return existing
	}
	entries := slices.Concat(existing, strings.Split(env, ","))
	slices.Sort(entries)
	return slices.Compact(entries)
}

// addWebExtraExposedPorts returns existing with the entries that
// --web-extra-exposed-ports-add adds. An entry with a known name changes only
// the given keys, and an empty value unsets a key.
func addWebExtraExposedPorts(existing []ddevapp.WebExposedPort, values []string) ([]ddevapp.WebExposedPort, error) {
	entries := slices.Clone(existing)
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || value == `""` || value == `''` {
			continue
		}
		scalars, lists, err := parseExposedPort(value)
		if err != nil {
			return nil, fmt.Errorf("invalid web_extra_exposed_ports entry '%s': %w", value, err)
		}
		name := scalars["name"]
		i := slices.IndexFunc(entries, func(p ddevapp.WebExposedPort) bool { return p.Name == name })
		if i == -1 {
			entries = append(entries, ddevapp.WebExposedPort{Name: name})
			i = len(entries) - 1
		}
		for key, field := range map[string]*int{
			"container_port": &entries[i].WebContainerPort,
			"http_port":      &entries[i].HTTPPort,
			"https_port":     &entries[i].HTTPSPort,
		} {
			port, ok := scalars[key]
			if !ok {
				continue
			}
			*field = 0
			if port == "" {
				continue
			}
			if *field, err = strconv.Atoi(port); err != nil {
				return nil, fmt.Errorf("invalid web_extra_exposed_ports entry '%s': %s '%s' is not a number", value, key, port)
			}
		}
		if hostnames, ok := lists["additional_hostnames"]; ok {
			entries[i].AdditionalHostnames = hostnames
		}
		if fqdns, ok := lists["additional_fqdns"]; ok {
			entries[i].AdditionalFQDNs = fqdns
		}
	}
	return entries, nil
}

// parseExposedPort splits comma-separated key=value items. An item without "="
// is one more value of the list before it, as in additional_hostnames=a,b.
func parseExposedPort(value string) (scalars map[string]string, lists map[string][]string, err error) {
	scalars, lists = map[string]string{}, map[string][]string{}
	key := ""
	for item := range strings.SplitSeq(value, ",") {
		val := strings.TrimSpace(item)
		if k, v, found := strings.Cut(item, "="); found {
			key, val = strings.TrimSpace(k), strings.TrimSpace(v)
		} else if _, isList := lists[key]; !isList {
			return nil, nil, fmt.Errorf("'%s' is not key=value", val)
		}
		switch key {
		case "name", "container_port", "http_port", "https_port":
			scalars[key] = val
		case "additional_hostnames", "additional_fqdns":
			if lists[key] == nil {
				lists[key] = []string{}
			}
			if val != "" {
				lists[key] = append(lists[key], val)
			}
		default:
			return nil, nil, fmt.Errorf("unknown key '%s'", key)
		}
	}
	if scalars["name"] == "" {
		return nil, nil, errors.New("it needs a name")
	}
	return scalars, lists, nil
}
