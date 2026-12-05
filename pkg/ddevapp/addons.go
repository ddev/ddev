package ddevapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	goexec "os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"

	"dario.cat/mergo"
	"github.com/ddev/ddev/pkg/archive"
	"github.com/ddev/ddev/pkg/config/remoteconfig/downloader"
	"github.com/ddev/ddev/pkg/config/remoteconfig/storage"
	"github.com/ddev/ddev/pkg/config/remoteconfig/types"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/github"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/mattn/go-isatty"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/otiai10/copy"
	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v4"
)

const AddonMetadataDir = "addon-metadata"

// PHP strict mode template - equivalent to bash 'set -eu -o pipefail'
const phpStrictModeTemplate = `<?php
// PHP strict error handling equivalent to bash 'set -eu -o pipefail'
error_reporting(E_ALL);
ini_set('display_errors', 1);
set_error_handler(function($severity, $message, $file, $line) {
    throw new ErrorException($message, 0, $severity, $file, $line);
});
?>`

// Shell script template for PHP action execution
const phpActionShellScriptTemplate = `
# First create and validate the original PHP action (before strict mode)
cat > /tmp/original-script.php << 'DDEV_PHP_ORIGINAL_EOF'
%s
DDEV_PHP_ORIGINAL_EOF

# Validate original PHP syntax - exit early if invalid
# Suppress success output but preserve error output
php -l /tmp/original-script.php > /dev/null
original_syntax_check_exit_code=$?
if [ $original_syntax_check_exit_code -ne 0 ]; then
    # Re-run to show error output to user
    php -l /tmp/original-script.php
    echo "PHP syntax validation failed on original action"
    exit $original_syntax_check_exit_code
fi

# If original syntax is valid, create the script with strict mode and execute
cat > /tmp/addon-script.php << 'DDEV_PHP_EOF'
%s
DDEV_PHP_EOF

# Execute the script with strict mode
cd /var/www/html/.ddev
php /tmp/addon-script.php
`

// Format of install.yaml
type InstallDesc struct {
	// Name must be unique in a project; it will overwrite any existing add-on with the same name.
	Name                  string            `yaml:"name"`
	ProjectFiles          []string          `yaml:"project_files"`
	GlobalFiles           []string          `yaml:"global_files,omitempty"`
	DdevVersionConstraint string            `yaml:"ddev_version_constraint,omitempty"`
	Dependencies          []string          `yaml:"dependencies,omitempty"`
	PreInstallActions     []string          `yaml:"pre_install_actions,omitempty"`
	PostInstallActions    []string          `yaml:"post_install_actions,omitempty"`
	RemovalActions        []string          `yaml:"removal_actions,omitempty"`
	YamlReadFiles         map[string]string `yaml:"yaml_read_files"`
	Image                 string            `yaml:"image,omitempty"`
}

// format of the add-on manifest file
type AddonManifest struct {
	Name           string   `yaml:"name"`
	Repository     string   `yaml:"repository"`
	Version        string   `yaml:"version"`
	Dependencies   []string `yaml:"dependencies,omitempty"`
	InstallDate    string   `yaml:"install_date"`
	ProjectFiles   []string `yaml:"project_files"`
	GlobalFiles    []string `yaml:"global_files"`
	RemovalActions []string `yaml:"removal_actions"`
}

// GetInstalledAddons returns a list of the installed add-ons
func GetInstalledAddons(app *DdevApp) []AddonManifest {
	metadataDir := app.GetConfigPath(AddonMetadataDir)
	err := os.MkdirAll(metadataDir, 0755)
	if err != nil {
		util.Failed("Error creating metadata directory: %v", err)
	}
	// Read the contents of the .ddev/addon-metadata directory (directories)
	dirs, err := os.ReadDir(metadataDir)
	if err != nil {
		util.Failed("Error reading metadata directory: %v", err)
	}
	manifests := []AddonManifest{}

	// Loop through the directories in the .ddev/addon-metadata directory
	for _, d := range dirs {
		// Check if the file is a directory
		if d.IsDir() {
			// Read the contents of the manifest file
			manifestFile := filepath.Join(metadataDir, d.Name(), "manifest.yaml")
			manifestBytes, err := os.ReadFile(manifestFile)
			if err != nil {
				util.Warning("No manifest file found at %s: %v", manifestFile, err)
				continue
			}

			// Parse the manifest file
			var manifest AddonManifest
			err = yaml.Unmarshal(manifestBytes, &manifest)
			if err != nil {
				util.Failed("Unable to parse manifest file: %v", err)
			}
			manifests = append(manifests, manifest)
		}
	}
	return manifests
}

// GetInstalledAddonNames returns a list of the names of installed add-ons
func GetInstalledAddonNames(app *DdevApp) []string {
	manifests := GetInstalledAddons(app)
	names := []string{}
	for _, manifest := range manifests {
		names = append(names, manifest.Name)
	}
	return names
}

// GetInstalledAddonRepositories returns the GitHub "owner/repo" of each
// installed add-on, index-aligned with GetInstalledAddonNames. Non-GitHub
// installs (directory, tarball, or URL sources) report an empty string
// rather than a raw local path.
func GetInstalledAddonRepositories(app *DdevApp) []string {
	manifests := GetInstalledAddons(app)
	repositories := []string{}
	for _, manifest := range manifests {
		if IsGithubRef(manifest.Repository) {
			repositories = append(repositories, manifest.Repository)
		} else {
			repositories = append(repositories, "")
		}
	}
	return repositories
}

// GetInstalledAddonProjectFiles returns a list of project files installed by add-ons
func GetInstalledAddonProjectFiles(app *DdevApp) []string {
	manifests := GetInstalledAddons(app)
	uniqueFilesMap := make(map[string]struct{})
	for _, manifest := range manifests {
		for _, file := range manifest.ProjectFiles {
			uniqueFilesMap[filepath.Join(app.AppConfDir(), file)] = struct{}{}
		}
	}
	uniqueFiles := make([]string, 0, len(uniqueFilesMap))
	for file := range uniqueFilesMap {
		uniqueFiles = append(uniqueFiles, file)
	}
	return uniqueFiles
}

// ProcessAddonAction takes a stanza from yaml exec section and executes it, optionally in a container.
func ProcessAddonAction(action string, installDesc InstallDesc, app *DdevApp, verbose bool) error {
	if app == nil {
		return fmt.Errorf("app is required to ProcessAddonAction")
	}
	// Check if the action starts with <?php
	if strings.HasPrefix(strings.TrimSpace(action), "<?php") {
		return processPHPAction(action, installDesc, app, verbose)
	}
	return processBashHostAction(action, installDesc, app, verbose)
}

// processBashHostAction executes a bash action on the host system
func processBashHostAction(action string, installDesc InstallDesc, app *DdevApp, verbose bool) error {
	env, err := getInjectedEnvForBash(app, installDesc)
	if err != nil {
		return fmt.Errorf("unable to get injected env for bash: %v", err)
	}
	// Default behavior for bash actions
	action = "set -eu -o pipefail\n" + action
	t, err := template.New("ProcessAddonAction").Funcs(getTemplateFuncMap()).Parse(action)
	if err != nil {
		return fmt.Errorf("could not parse action '%s': %v", action, err)
	}

	yamlMap := make(map[string]any)
	yamlMap["DdevGlobalConfig"], err = util.YamlFileToMap(globalconfig.GetGlobalConfigPath())
	if err != nil {
		util.Warning("Unable to read file %s: %v", globalconfig.GetGlobalConfigPath(), err)
	}

	for name, f := range installDesc.YamlReadFiles {
		fullPath := filepath.Join(app.GetAppRoot(), os.ExpandEnv(f))
		yamlMap[name], err = util.YamlFileToMap(fullPath)
		if err != nil {
			util.Warning("Unable to import yaml file %s: %v", fullPath, err)
		}
	}
	// Get project config with overrides
	var projectConfigMap map[string]any
	if b, err := yaml.Marshal(app); err != nil {
		util.Warning("Unable to marshal app: %v", err)
	} else if err = yaml.Unmarshal(b, &projectConfigMap); err != nil {
		util.Warning("Unable to unmarshal app: %v", err)
	} else {
		yamlMap["DdevProjectConfig"] = projectConfigMap
	}

	dict, err := util.YamlToDict(yamlMap)
	if err != nil {
		return fmt.Errorf("unable to YamlToDict: %v", err)
	}

	var doc bytes.Buffer
	err = t.Execute(&doc, dict)
	if err != nil {
		return fmt.Errorf("could not parse/execute action '%s': %v", action, err)
	}
	action = doc.String()

	desc := GetAddonDdevDescription(action)
	if verbose {
		action = "set -x; " + action
	}
	// The env line is added after template execution and set -x so that
	// .env values are never parsed as templates, traced, or shown in errors.
	script := action
	if env != "" {
		script = env + "\n" + action
	}

	scriptFile, err := writeBashScript(script)
	if err != nil {
		return fmt.Errorf("unable to write bash action script: %v", err)
	}
	defer os.Remove(scriptFile)

	out := ""
	interactiveAction := GetAddonDdevInteractive(action)
	interactiveTerminal := isatty.IsTerminal(os.Stdin.Fd()) && !output.JSONOutput
	if interactiveAction && interactiveTerminal {
		if desc != "" {
			output.UserOut.Infof("%s  %s (bash)", "\u2699\ufe0f", desc)
		}
		err = exec.RunInteractiveCommand(util.FindBashPath(), []string{scriptFile})
	} else {
		out, err = exec.RunHostCommand(util.FindBashPath(), scriptFile)
	}
	if err != nil {
		warningCode := GetAddonDdevWarningExitCode(action)
		if warningCode > 0 {
			if exitErr, ok := errors.AsType[*goexec.ExitError](err); ok {
				// Get the exit code
				exitCode := exitErr.ExitCode()
				if exitCode == warningCode {
					if desc != "" {
						util.Warning("%s %s (bash)", "\U000026A0\U0000FE0F", desc)
					}
					err = nil
				}
			}
		}
		if err != nil {
			if desc != "" {
				util.Warning("%c %s (bash)", '\U0001F44E', desc)
			}
			err = fmt.Errorf("unable to run bash action %v: %v, output=%s", action, err, out)
		}
	} else {
		if desc != "" {
			util.Success("%c %s (bash)", '\U0001F44D', desc)
		}
	}
	if len(out) > 0 {
		util.Warning(out)
	}
	return err
}

// writeBashScript writes script to a temp file and returns its path with
// forward slashes, for running as "bash <path>". Passing the script with
// "bash -c" instead would let Git Bash on Windows turn each \\ into \ while
// it parses the Windows command line. The caller removes the file.
func writeBashScript(script string) (string, error) {
	f, err := os.CreateTemp("", "ddev-addon-action-*.sh")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(script)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return filepath.ToSlash(f.Name()), nil
}

// getInjectedEnvForBash returns bash export string for env variables
// that will be used in PreInstallActions and PostInstallActions
func getInjectedEnvForBash(app *DdevApp, installDesc InstallDesc) (string, error) {
	if app == nil {
		return "", nil
	}
	envMap, err := app.ReadEnvFilesForTarget(installDesc.Name)
	if err != nil {
		return "", err
	}
	return bashExportLine(envMap), nil
}

var bashVarName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// bashReadonlyVars are variables bash sets as readonly, so exporting them fails.
var bashReadonlyVars = []string{"BASHOPTS", "BASH_VERSINFO", "EUID", "PPID", "SHELLOPTS", "UID"}

// bashExportLine returns a bash export statement that sets each variable
// in envMap to its literal value, or "" if there is nothing to export.
// Values are single-quoted, so no character in them is interpreted by bash.
// Keys bash can't export, such as FOO.BAR or the readonly UID, are skipped,
// because export would print an error, and for an invalid name, the value.
func bashExportLine(envMap map[string]string) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(envMap)) {
		if bashVarName.MatchString(k) && !slices.Contains(bashReadonlyVars, k) {
			fmt.Fprintf(&b, " %s='%s'", k, strings.ReplaceAll(envMap[k], `'`, `'\''`))
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "export" + b.String()
}

// processPHPAction executes a PHP action in a container
func processPHPAction(action string, installDesc InstallDesc, app *DdevApp, verbose bool) error {
	// Extract description before processing
	desc := GetAddonDdevDescription(action)

	// Store the original action for validation
	originalAction := action

	image := installDesc.Image
	// Use the default ddev-webserver as the image if none is specified
	if image == "" {
		image = app.WebImage
	}

	// Validate included/required files on the host (since we need to read from filesystem)
	err := validatePHPIncludesAndRequires(action, app, image)
	if err != nil {
		return fmt.Errorf("PHP include/require validation error: %v", err)
	}

	// Inject PHP strict error handling
	action = injectPHPStrictMode(action)

	// Create configuration files for PHP action access (optional for tests and removal actions)
	err = createConfigurationFiles(app)
	if err != nil {
		return fmt.Errorf("failed to create configuration files for PHP action: %w", err)
	}

	// On Lima/Colima/Rancher Desktop/apple container, VirtioFS bind mounts can have a
	// brief propagation delay for newly created files. Add-on installation is infrequent
	// so a short sleep is acceptable to avoid an intermittent "file not found" race.
	if dockerutil.IsColima() || dockerutil.IsLima() || dockerutil.IsRancherDesktop() || dockerutil.IsAppleContainer() {
		time.Sleep(500 * time.Millisecond)
	}

	// Create a shell script that validates original PHP syntax first, then executes with strict mode
	shellScript := fmt.Sprintf(phpActionShellScriptTemplate, originalAction, action)

	cmd := []string{"sh", "-c", shellScript}

	// Build environment variables array with standard DDEV variables
	env, err := buildPHPActionEnvironment(app, installDesc, verbose)
	if err != nil {
		return fmt.Errorf("failed to build PHP action environment: %v", err)
	}

	uidStr, _, _ := dockerutil.GetContainerUser()

	if dockerutil.IsDockerRootless() {
		uidStr = "0"
	}

	config := &container.Config{
		Image:      image,
		Cmd:        cmd,
		WorkingDir: "/var/www/html/.ddev",
		Env:        env,
		User:       uidStr,
	}

	hostConfig := &container.HostConfig{
		Mounts: []mount.Mount{
			{
				Type:   mount.TypeBind,
				Source: app.AppRoot,
				Target: "/var/www/html",
			},
		},
	}

	_, out, err := dockerutil.RunSimpleContainerExtended("php-action-"+util.RandString(6), config, hostConfig, true, 30*time.Minute)
	out = strings.TrimSpace(out)

	if err != nil {
		if desc != "" {
			util.Warning("%c %s (PHP)", '\U0001F44E', desc) // 👎 error emoji
		}
		// Include output in error message for debugging
		if out != "" {
			return fmt.Errorf("PHP script failed: %v - Output: %s", err, out)
		}
		return fmt.Errorf("PHP script failed: %v", err)
	}

	// Show description on success
	if desc != "" {
		util.Success("%c %s (PHP)", '\U0001F44D', desc) // 👍 success emoji
	}
	// Display captured output
	if out != "" {
		output.UserOut.Println(out)
	}
	return nil
}

// createConfigurationFiles creates temporary YAML configuration files for PHP actions
func createConfigurationFiles(app *DdevApp) error {
	configDir := filepath.Join(app.AppConfDir(), ".ddev-config")

	// Create the .ddev-config directory
	err := os.MkdirAll(configDir, 0755)
	if err != nil {
		return fmt.Errorf("failed to create config directory %s: %v", configDir, err)
	}

	// Generate project configuration YAML
	projectConfigYAML, err := app.GetProcessedProjectConfigYAML()
	if err != nil {
		return fmt.Errorf("failed to generate project configuration: %v", err)
	}

	// Write project configuration file
	projectConfigPath := filepath.Join(configDir, "project_config.yaml")
	err = os.WriteFile(projectConfigPath, projectConfigYAML, 0644)
	if err != nil {
		return fmt.Errorf("failed to write project config file %s: %v", projectConfigPath, err)
	}

	// Generate global configuration YAML
	globalConfigYAML, err := globalconfig.GetGlobalConfigYAML()
	if err != nil {
		return fmt.Errorf("failed to generate global configuration: %v", err)
	}

	// Write global configuration file
	globalConfigPath := filepath.Join(configDir, "global_config.yaml")
	err = os.WriteFile(globalConfigPath, globalConfigYAML, 0644)
	if err != nil {
		return fmt.Errorf("failed to write global config file %s: %v", globalConfigPath, err)
	}

	return nil
}

// CleanupConfigurationFiles removes temporary configuration files created for PHP actions
func (app *DdevApp) CleanupConfigurationFiles() error {
	configDir := filepath.Join(app.AppConfDir(), ".ddev-config")
	if fileutil.FileExists(configDir) {
		return os.RemoveAll(configDir)
	}
	return nil
}

// buildPHPActionEnvironment creates the environment variables for PHP actions
func buildPHPActionEnvironment(app *DdevApp, installDesc InstallDesc, verbose bool) ([]string, error) {
	// Start with Docker environment variables
	envMap := app.DockerEnv()
	if verbose {
		envMap["DDEV_VERBOSE"] = "true"
	}

	// Add all environment variables from the env files targeting the add-on
	addonEnvMap, err := app.ReadEnvFilesForTarget(installDesc.Name)
	if err != nil {
		return nil, err
	}

	// Merge addon-specific environment variables using mergo
	if len(addonEnvMap) > 0 {
		err = mergo.Merge(&envMap, addonEnvMap, mergo.WithOverride)
		if err != nil {
			return nil, fmt.Errorf("unable to merge addon environment variables: %v", err)
		}
	}
	// Use the in-container version of approot
	envMap["DDEV_APPROOT"] = "/var/www/html"

	// Convert map to slice
	var env []string
	for k, v := range envMap {
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}

	return env, nil
}

// injectPHPStrictMode adds PHP strict error handling to the action
func injectPHPStrictMode(action string) string {
	// Add strict mode - prepend complete PHP block or replace existing <?php with enhanced version
	if !strings.HasPrefix(strings.TrimSpace(action), "<?php") {
		return phpStrictModeTemplate + "\n" + action
	}

	// If it already starts with <?php, replace the opening with strict mode and continue with original content
	lines := strings.Split(action, "\n")
	if len(lines) > 0 {
		firstLine := strings.TrimSpace(lines[0])
		if firstLine == "<?php" {
			// Replace the <?php line with complete strict mode block, but without the closing ?>
			strictModeLines := strings.Split(phpStrictModeTemplate, "\n")
			// Remove the closing ?> from strict mode so it continues seamlessly
			strictModeWithoutClose := strings.Join(strictModeLines[:len(strictModeLines)-1], "\n")
			// Combine strict mode with the rest of the original action (skipping the original <?php line)
			return strictModeWithoutClose + "\n" + strings.Join(lines[1:], "\n")
		}
	}

	return action
}

// validatePHPSyntax validates PHP syntax by running php -l in a container
// This is used only for validating included/required files
func validatePHPSyntax(phpCode string, app *DdevApp, image string) error {
	// Use the provided image or default
	if image == "" {
		image = app.WebImage
	}

	// Create a shell script that writes the PHP code and validates it
	// Exit with error code if syntax check fails
	shellScript := fmt.Sprintf(`
cat > /tmp/validate-script.php << 'DDEV_PHP_VALIDATE_EOF'
%s
DDEV_PHP_VALIDATE_EOF

# Run PHP syntax check - suppress success output but preserve error output
php -l /tmp/validate-script.php > /dev/null
exit_code=$?
if [ $exit_code -ne 0 ]; then
    # Re-run to show error output to user
    php -l /tmp/validate-script.php
    echo "PHP syntax validation failed"
    exit $exit_code
fi
`, phpCode)

	_, out, err := dockerutil.RunSimpleContainer(image, "php-validate-"+util.RandString(6), []string{"sh", "-c", shellScript}, []string{}, []string{}, []string{}, "", true, false, nil, nil, nil)
	out = strings.TrimSpace(out)

	if err != nil {
		// Include validation output in error message for debugging
		if out != "" {
			return fmt.Errorf("PHP syntax validation failed: %s", out)
		}
		return fmt.Errorf("PHP syntax validation failed: %v", err)
	}

	return nil
}

// validatePHPIncludesAndRequires validates PHP syntax of included/required files
func validatePHPIncludesAndRequires(phpCode string, app *DdevApp, image string) error {
	// First check if this is actually PHP code by looking for standard PHP opening tags
	if !strings.Contains(phpCode, "<?php") {
		return nil // Not PHP code, no validation needed
	}

	// Extract include/require statements with proper regex
	// Matches: include, include_once, require, require_once followed by file references
	// Fixed: OLD pattern `.*\.(php|inc)` would truncate at first .php, missing closing quotes
	// Example: "require 'redis/scripts/setup-drupal-settings.php';" would only match up to ".php"
	// NEW pattern captures complete statements including semicolons and closing quotes
	includePattern := `(include|include_once|require|require_once)[[:space:]]+.*\.(php|inc)[^;]*;?`
	matches := nodeps.GrepStringInBuffer(phpCode, includePattern)

	if len(matches) == 0 {
		return nil // No includes/requires found
	}

	for _, match := range matches {
		// Extract potential file paths from the include/require statement
		// Handle common PHP include patterns:
		// - include 'file.php';
		// - require_once("config.inc");
		// - include __DIR__ . '/helper.php';
		filePaths := extractPHPFilePaths(match)

		for _, filePath := range filePaths {
			if filePath == "" {
				continue
			}

			// Skip dynamic includes (variables, function calls, etc.)
			if containsDynamicContent(filePath) {
				util.Warning("Skipping validation of dynamic include: %s", filePath)
				continue
			}

			// Try to locate and validate the file
			err := validateIncludedFile(filePath, app, image)
			if err != nil {
				return fmt.Errorf("validation failed for included file %s: %w", filePath, err)
			}
		}
	}

	return nil
}

// extractPHPFilePaths extracts potential PHP file paths from an include/require statement
func extractPHPFilePaths(statement string) []string {
	var paths []string

	// Look for quoted strings that end with .php or .inc
	quotedPattern := `['"]([^'"]*\.(php|inc))['"]`
	matches := nodeps.GrepStringInBuffer(statement, quotedPattern)

	for _, match := range matches {
		// Extract the path from within quotes
		if start := strings.IndexAny(match, `'"`); start != -1 {
			quote := match[start]
			if end := strings.IndexByte(match[start+1:], quote); end != -1 {
				path := match[start+1 : start+1+end]
				if path != "" {
					paths = append(paths, path)
				}
			}
		}
	}

	return paths
}

// containsDynamicContent checks if a file path contains dynamic elements
func containsDynamicContent(filePath string) bool {
	// Skip paths with variables, function calls, or concatenation
	dynamicPatterns := []string{"$", "__DIR__", "__FILE__", "dirname", "realpath", "getcwd"}

	// Fixed: OLD code had "." in dynamicPatterns, incorrectly flagging normal file extensions
	// Example: "setup-drupal-settings.php" was flagged as dynamic due to the ".php" extension
	// NEW code only flags concatenation patterns with spaces around the dot operator
	if strings.Contains(filePath, " . ") || strings.Contains(filePath, ". ") || strings.Contains(filePath, " .") {
		return true
	}

	for _, pattern := range dynamicPatterns {
		if strings.Contains(filePath, pattern) {
			return true
		}
	}

	return false
}

// validateIncludedFile locates and validates a PHP file referenced by include/require
func validateIncludedFile(filePath string, app *DdevApp, image string) error {
	// Try multiple potential locations for the file
	searchPaths := []string{
		filepath.Join(app.AppConfDir(), filePath),       // Relative to .ddev/
		filepath.Join(app.AppRoot, filePath),            // Relative to project root
		filepath.Join(app.AppConfDir(), "..", filePath), // Relative to .ddev parent
	}

	var fullPath string
	var found bool

	for _, searchPath := range searchPaths {
		if fileutil.FileExists(searchPath) {
			fullPath = searchPath
			found = true
			break
		}
	}

	if !found {
		util.Warning("Include/require file not found for validation: %s", filePath)
		return nil // Don't fail validation for missing files - they might be created dynamically
	}

	// Read and validate the included file
	includedContent, err := os.ReadFile(fullPath)
	if err != nil {
		return fmt.Errorf("failed to read included file: %w", err)
	}

	// Only validate files that appear to contain PHP code
	content := string(includedContent)
	if strings.Contains(content, "<?php") || filepath.Ext(fullPath) == ".php" {
		err = validatePHPSyntax(content, app, image)
		if err != nil {
			return fmt.Errorf("PHP syntax error in included file: %w", err)
		}
	}

	return nil
}

// GetAddonDdevDescription returns what follows #ddev-description: in any line in action
func GetAddonDdevDescription(action string) string {
	descLines := nodeps.GrepStringInBuffer(action, `[\r\n]*#ddev-description:.*[\r\n]+`)
	if len(descLines) > 0 {
		d := strings.Split(descLines[0], ":")
		if len(d) > 1 {
			return strings.Trim(d[1], "\r\n\t")
		}
	}
	return ""
}

// GetAddonDdevInteractive returns whether the action is marked for interactive execution
func GetAddonDdevInteractive(action string) bool {
	return len(nodeps.GrepStringInBuffer(action, `[\r\n]*#ddev-interactive[\r\n]+`)) > 0
}

// GetAddonDdevWarningExitCode returns the integer following #ddev-warning-exit-code in the last match in action
// If no matches are found or the value is not an integer, returns 0
func GetAddonDdevWarningExitCode(action string) int {
	warnLines := nodeps.GrepStringInBuffer(action, `[\r\n]*#ddev-warning-exit-code:[ ]*[1-9][0-9]*[\r\n]+`)
	if len(warnLines) > 0 {
		// Get the last match if there are multiple
		lastLine := warnLines[len(warnLines)-1]
		parts := strings.Split(lastLine, ":")
		if len(parts) > 1 {
			codeStr := strings.Trim(parts[1], "\r\n\t ")
			// Try to convert to integer
			if code, err := strconv.Atoi(codeStr); err == nil {
				return code
			}
		}
	}
	return 0
}

// ListAvailableAddonsFromRegistry returns the list of addons from the registry
func ListAvailableAddonsFromRegistry() ([]types.Addon, error) {
	addonData, err := getAddonRegistryWithFallback()
	if err != nil {
		return nil, err
	}
	return addonData.Addons, nil
}

// getAddonRegistryWithFallback retrieves addon data from cache or downloads if stale
// It respects the UpdateInterval setting from global config
func getAddonRegistryWithFallback() (*types.AddonData, error) {
	globalDir := globalconfig.GetGlobalDdevDir()
	cacheFile := filepath.Join(globalDir, ".addon-data")
	addonStorage := storage.NewAddonFileStorage(cacheFile)

	// Try to read from cache first
	cachedData, err := addonStorage.Read()

	// Check if cache is stale
	cacheIsStale := true
	if err == nil && len(cachedData.Addons) > 0 {
		// Get file modification time to check staleness
		fileInfo, statErr := os.Stat(cacheFile)
		if statErr == nil {
			updateInterval := globalconfig.DdevGlobalConfig.RemoteConfig.UpdateInterval
			if updateInterval <= 0 {
				updateInterval = 24 // Default to 24 hours if not set
			}
			staleTime := time.Duration(updateInterval) * time.Hour
			cacheIsStale = fileInfo.ModTime().Add(staleTime).Before(time.Now())
		}
	}

	// If cache is fresh, return it
	if !cacheIsStale {
		return cachedData, nil
	}

	// Cache is stale or missing, try to download fresh data
	freshData, downloadErr := downloadAddonRegistry()
	if downloadErr == nil {
		return freshData, nil
	}

	// Download failed, return cached data if we have it
	if err == nil && len(cachedData.Addons) > 0 {
		// Return stale cache as fallback
		return cachedData, nil
	}

	// Both download and cache failed
	return nil, fmt.Errorf("failed to download add-on registry and no cache available: %w", downloadErr)
}

// downloadAddonRegistry downloads the add-on registry from the configured URL
// and caches it in the global config directory
func downloadAddonRegistry() (*types.AddonData, error) {
	// Get the addon data URL from global config, or use default
	addonDataURL := globalconfig.DdevGlobalConfig.RemoteConfig.AddonDataURL
	if addonDataURL == "" {
		addonDataURL = globalconfig.DefaultAddonDataURL
	}

	// Create downloader
	d := downloader.NewURLJSONCDownloader(addonDataURL)

	// Download the data with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var addonData types.AddonData
	err := d.Download(ctx, &addonData)
	if err != nil {
		return nil, fmt.Errorf("downloading add-on registry from %s: %w", addonDataURL, err)
	}

	// Validate downloaded data
	if len(addonData.Addons) == 0 {
		return nil, fmt.Errorf("downloaded add-on registry from %s is empty", addonDataURL)
	}

	// Store in global config directory
	globalDir := globalconfig.GetGlobalDdevDir()
	addonStorage := storage.NewAddonFileStorage(filepath.Join(globalDir, ".addon-data"))
	err = addonStorage.Write(&addonData)
	if err != nil {
		return nil, fmt.Errorf("failed to write add-on registry to cache: %w", err)
	}

	return &addonData, nil
}

// GetAddonTarballURL retrieves the tarball URL for an addon from the add-on registry
// based on the provided owner/repo and flags.
//
// Parameters:
//   - ownerRepo: The owner/repo string (e.g., "ddev/ddev-redis")
//   - gitRef: Specific git reference to install - can be a tag (v1.2.3), branch name (main), or commit SHA
//   - defaultBranch: If true, use the default_branch from registry instead of latest release tag
//   - prNumber: If non-zero, use refs/pull/{prNumber}/head
//
// Returns:
//   - tarballURL: The GitHub tarball URL to download
//   - version: The version string (tag, branch, or PR reference)
//   - error: Any error encountered
func GetAddonTarballURL(ownerRepo, gitRef string, defaultBranch bool, prNumber int) (tarballURL, version string, err error) {
	// Parse owner/repo
	parts := strings.Split(ownerRepo, "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid add-on format '%s', expected owner/repo", ownerRepo)
	}
	owner, repo := parts[0], parts[1]
	baseURL := fmt.Sprintf("https://github.com/%s/%s/tarball", owner, repo)

	// If specific git ref is requested, use it directly
	if gitRef != "" {
		tarballURL = fmt.Sprintf("%s/%s", baseURL, gitRef)
		return tarballURL, gitRef, nil
	}

	// If PR number is specified, use it
	if prNumber > 0 {
		tarballURL = fmt.Sprintf("%s/refs/pull/%d/head", baseURL, prNumber)
		version = fmt.Sprintf("pr-%d", prNumber)
		return tarballURL, version, nil
	}

	// Use cached registry to get latest commit from default_branch
	if defaultBranch {
		addonData, err := getAddonRegistryWithFallback()
		if err != nil {
			return "", "", fmt.Errorf("failed to get add-on registry: %w", err)
		}

		addon := addonData.FindAddon(ownerRepo)
		if addon == nil {
			return "", "", fmt.Errorf("add-on '%s' not found in registry", ownerRepo)
		}

		if !addon.DefaultBranch.IsSet || addon.DefaultBranch.Value == "" {
			return "", "", fmt.Errorf("add-on '%s' has no default_branch specified in registry", ownerRepo)
		}
		tarballURL = fmt.Sprintf("%s/%s", baseURL, addon.DefaultBranch.Value)
		version = addon.DefaultBranch.Value
		return tarballURL, version, nil
	}

	// For default behavior (no flags), try GitHub API first for fresh release info
	// This ensures users get the latest release, falling back to registry if API fails
	tarballURL, version, err = github.GetGitHubRelease(owner, repo, "")
	if err == nil {
		// Successfully got fresh release from GitHub
		return tarballURL, version, nil
	}

	// GitHub API failed (rate limit, network, etc.), fall back to cached registry
	util.Warning("Warning: %v\nFalling back to cached add-on registry...", err)
	addonData, cacheErr := getAddonRegistryWithFallback()
	if cacheErr != nil {
		// Both GitHub and cache failed, return the GitHub error
		return "", "", err
	}

	addon := addonData.FindAddon(ownerRepo)
	if addon == nil {
		return "", "", fmt.Errorf("add-on '%s' not found in cached add-on registry", ownerRepo)
	}

	// Use cached tag_name
	if !addon.TagName.IsSet || addon.TagName.Value == "" {
		return "", "", fmt.Errorf("add-on '%s' has no releases in cached add-on registry", ownerRepo)
	}

	tarballURL = fmt.Sprintf("%s/%s", baseURL, addon.TagName.Value)
	version = addon.TagName.Value
	return tarballURL, version, nil
}

// GetAddonNamesFunc returns a function for autocomplete that provides addon names
// from the cached add-on registry.
// If numArgs is 0, completion will be provided for infinite arguments,
// otherwise it will only be provided for the numArgs number of arguments.
func GetAddonNamesFunc(numArgs int) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		// Don't provide completions if the user keeps hitting space after
		// exhausting all the valid arguments.
		if numArgs > 0 && len(args)+1 > numArgs {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		addons, err := ListAvailableAddonsFromRegistry()
		if err != nil {
			// If we can't get add-ons, fall back to file completion
			return nil, cobra.ShellCompDirectiveDefault
		}

		// Extract addon names in owner/repo format
		// Don't show arguments that are already written on the command line
		var addonNames []string
		for _, addon := range addons {
			addonName := fmt.Sprintf("%s/%s", addon.User, addon.Repo)
			if !slices.Contains(args, addonName) {
				addonNames = append(addonNames, addonName)
			}
		}

		return addonNames, cobra.ShellCompDirectiveDefault
	}
}

// RemoveAddon removes an addon, taking care to respect #ddev-generated
// addonName can be the "Name", or the full "Repository" like ddev/ddev-redis, or
// the final par of the repository name like ddev-redis
func RemoveAddon(app *DdevApp, addonName string, verbose bool, skipRemovalActions bool) error {
	if addonName == "" {
		return fmt.Errorf("no add-on name specified for removal")
	}

	manifests, err := GatherAllManifests(app)
	if err != nil {
		util.Failed("Unable to gather all manifests: %v", err)
	}

	var manifestData AddonManifest
	var ok bool

	if manifestData, ok = manifests[addonName]; !ok {
		util.Failed("The add-on '%s' does not seem to have a manifest file; please upgrade it.\nUse `ddev add-on list --installed` to see installed add-ons.\n", addonName)
	}

	// Check if any other addons depend on the one being removed
	var dependentAddons []string
	seenDependents := make(map[string]bool) // Track seen addon names to avoid duplicates
	for name, manifest := range manifests {
		if name != addonName { // Skip the addon being removed
			for _, dep := range manifest.Dependencies {
				// Check dependency by both normalized name and repository match
				if dep == addonName ||
					(manifestData.Repository != "" && dep == manifestData.Repository) ||
					NormalizeAddonIdentifier(dep) == addonName {
					// Use the manifest's actual name to avoid duplicates
					actualAddonName := manifest.Name
					if !seenDependents[actualAddonName] {
						dependentAddons = append(dependentAddons, actualAddonName)
						seenDependents[actualAddonName] = true
					}
					break
				}
			}
		}
	}

	if len(dependentAddons) > 0 {
		return fmt.Errorf("cannot remove add-on '%s' because the following add-ons depend on it: %s", addonName, strings.Join(dependentAddons, ", "))
	}

	// Execute any removal actions
	if !skipRemovalActions {
		for i, action := range manifestData.RemovalActions {
			err = ProcessAddonAction(action, InstallDesc{}, app, verbose)
			if err != nil {
				desc := GetAddonDdevDescription(action)
				util.Warning("could not process removal action (%d) '%s': %v", i, desc, err)
			}
		}
	}

	// Remove any project files
	for _, f := range manifestData.ProjectFiles {
		p := app.GetConfigPath(f)
		err = fileutil.CheckSignatureOrNoFile(p, nodeps.DdevFileSignature)
		if err == nil {
			_ = os.RemoveAll(p)
		} else {
			util.Warning("Unwilling to remove '%s' because it does not have #ddev-generated in it: %v; you can manually delete it if it is safe to delete.", p, err)
		}
	}

	// Remove any global files
	globalDotDdev := filepath.Join(globalconfig.GetGlobalDdevDir())
	for _, f := range manifestData.GlobalFiles {
		p := filepath.Join(globalDotDdev, f)
		err = fileutil.CheckSignatureOrNoFile(p, nodeps.DdevFileSignature)
		if err == nil {
			_ = os.RemoveAll(p)
		} else {
			util.Warning("Unwilling to remove '%s' because it does not have #ddev-generated in it: %v; you can manually delete it if it is safe to delete.", p, err)
		}
	}
	if len(manifestData.Dependencies) > 0 {
		for _, dep := range manifestData.Dependencies {
			if m, ok := manifests[dep]; ok {
				util.Warning("The add-on you're removing ('%s') declares a dependency on '%s', which is not being removed. You may want to remove it manually if it is no longer needed.", addonName, m.Name)
			}
		}
	}

	// Clean up temporary configuration files created for PHP actions
	err = app.CleanupConfigurationFiles()
	if err != nil {
		util.Warning("Unable to clean up temporary configuration files: %v", err)
	}

	err = os.RemoveAll(app.GetConfigPath(filepath.Join(AddonMetadataDir, manifestData.Name)))
	if err != nil {
		return fmt.Errorf("error removing addon metadata directory %s: %v", manifestData.Name, err)
	}
	util.Success("Removed add-on %s", addonName)
	return nil
}

// Global variables to track installation stack for circular dependency detection
var installStack []string
var installStackMap map[string]bool

func init() {
	installStackMap = make(map[string]bool)
}

// ResetInstallStack clears the installation stack (for testing)
func ResetInstallStack() {
	installStack = []string{}
	installStackMap = make(map[string]bool)
}

// ParseRuntimeDependencies reads and parses a .runtime-deps file
func ParseRuntimeDependencies(runtimeDepsFile string) ([]string, error) {
	if !fileutil.FileExists(runtimeDepsFile) {
		return nil, nil // No runtime dependencies file
	}

	content, err := fileutil.ReadFileIntoString(runtimeDepsFile)
	if err != nil {
		return nil, fmt.Errorf("unable to read runtime dependencies file %s: %v", runtimeDepsFile, err)
	}

	var dependencies []string
	lines := strings.SplitSeq(content, "\n")
	for line := range lines {
		line = strings.TrimSpace(line)
		// Skip empty lines and comments
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		dependencies = append(dependencies, line)
	}

	return dependencies, nil
}

// NormalizeAddonIdentifier converts various addon identifier formats to a canonical form
// This helps detect circular dependencies when the same addon is referenced in different ways
func NormalizeAddonIdentifier(addonIdentifier string) string {
	// For GitHub URLs like https://github.com/owner/repo/archive/refs/tags/v1.0.0.tar.gz
	if strings.HasPrefix(addonIdentifier, "https://github.com/") {
		parts := strings.Split(addonIdentifier, "/")
		if len(parts) >= 5 {
			return parts[3] + "/" + parts[4] // Extract owner/repo
		}
	}

	// For owner/repo format, use as-is
	parts := strings.Split(addonIdentifier, "/")
	if len(parts) == 2 && !strings.Contains(addonIdentifier, ".") && !strings.HasPrefix(addonIdentifier, ".") {
		return addonIdentifier
	}

	// For local paths or other formats, use the basename without extension
	base := filepath.Base(addonIdentifier)
	// Remove common archive extensions
	for _, ext := range []string{".tar.gz", ".tgz", ".tar", ".zip"} {
		if before, ok := strings.CutSuffix(base, ext); ok {
			base = before
			break
		}
	}

	return base
}

// AddToInstallStack adds an addon to the installation stack and checks for circular dependencies
func AddToInstallStack(addonName string) error {
	// Normalize the addon identifier for consistent circular dependency detection
	normalizedName := NormalizeAddonIdentifier(addonName)

	// Check for circular dependencies using normalized name
	if installStackMap[normalizedName] {
		return fmt.Errorf("circular dependency detected: %s",
			strings.Join(append(installStack, addonName), " -> "))
	}
	installStack = append(installStack, addonName)
	installStackMap[normalizedName] = true
	return nil
}

// InstallDependencies installs a list of dependencies, checking if they're already installed
func InstallDependencies(app *DdevApp, dependencies []string, verbose bool) error {
	m, err := GatherAllManifests(app)
	if err != nil {
		return fmt.Errorf("unable to gather manifests: %w", err)
	}

	for _, dep := range dependencies {
		if !isDependencyInstalled(m, dep) {
			util.Success("Installing missing dependency: %s", dep)
			err = installAddonRecursive(app, dep, verbose)
			if err != nil {
				return fmt.Errorf("failed to install dependency '%s': %w", dep, err)
			}
			// Refresh manifest cache after installation
			m, _ = GatherAllManifests(app)
		} else if verbose {
			util.Success("Dependency '%s' is already installed", dep)
		}
	}
	return nil
}

// isDependencyInstalled checks if a dependency is already installed using multiple key formats
func isDependencyInstalled(manifests map[string]AddonManifest, dependency string) bool {
	// Try direct lookup first
	if _, exists := manifests[dependency]; exists {
		return true
	}

	// Try normalized identifier
	normalized := NormalizeAddonIdentifier(dependency)
	if _, exists := manifests[normalized]; exists {
		return true
	}

	// For local paths, check against repository values
	if fileutil.IsDirectory(dependency) || strings.Contains(dependency, "/") {
		absPath, err := filepath.Abs(dependency)
		if err == nil {
			if _, exists := manifests[absPath]; exists {
				return true
			}
		}
	}

	// Check if any manifest's repository matches this dependency
	for _, manifest := range manifests {
		if manifest.Repository == dependency {
			return true
		}
		// Also check normalized forms
		if NormalizeAddonIdentifier(manifest.Repository) == normalized {
			return true
		}
	}

	return false
}

// installAddonRecursive installs an addon and its dependencies recursively
func installAddonRecursive(app *DdevApp, addonName string, verbose bool) error {
	// Normalize the addon identifier for consistent circular dependency detection
	normalizedName := NormalizeAddonIdentifier(addonName)

	// Check for circular dependencies using normalized name
	if installStackMap[normalizedName] {
		return fmt.Errorf("circular dependency detected: %s",
			strings.Join(append(installStack, addonName), " -> "))
	}

	installStack = append(installStack, addonName)
	installStackMap[normalizedName] = true
	defer func() {
		// Clean up both slice and map using normalized name
		installStack = installStack[:len(installStack)-1]
		delete(installStackMap, normalizedName)
	}()

	// Handle different dependency formats (same as ddev add-on get)
	parts := strings.Split(addonName, "/")
	extractedDir := ""
	tarballURL := ""
	var cleanup func()

	switch {
	// Local directory path (check this first before GitHub parsing)
	case fileutil.IsDirectory(addonName):
		extractedDir = addonName
		if verbose {
			util.Success("Installing from local directory: %s", addonName)
		}

	// Local tarball file
	case fileutil.FileExists(addonName) && (strings.HasSuffix(filepath.Base(addonName), "tar.gz") || strings.HasSuffix(filepath.Base(addonName), "tar") || strings.HasSuffix(filepath.Base(addonName), "tgz")):
		var err error
		extractedDir, cleanup, err = archive.ExtractTarballWithCleanup(addonName, true)
		if err != nil {
			return fmt.Errorf("unable to extract %s: %v", addonName, err)
		}
		defer cleanup()

	// URL to tarball (including GitHub tarball URLs)
	case strings.HasPrefix(addonName, "http://") || strings.HasPrefix(addonName, "https://"):
		tarballURL = addonName
		var err error
		extractedDir, cleanup, err = archive.DownloadAndExtractTarball(tarballURL, true)
		if err != nil {
			return fmt.Errorf("unable to download %v: %v", addonName, err)
		}
		defer cleanup()

	// GitHub owner/repo format (check this last, and exclude paths)
	case len(parts) == 2 && !strings.Contains(addonName, ".") && !strings.HasPrefix(addonName, "."):
		return InstallAddonFromGitHub(app, addonName, "", verbose)

	default:
		return fmt.Errorf("unsupported dependency format: %s (must be owner/repo, /path/to/addon, or https://...)", addonName)
	}

	// If we have a local extraction, handle it directly
	if extractedDir != "" {
		return InstallAddonFromDirectory(app, extractedDir, addonName, "unknown", verbose)
	}

	return fmt.Errorf("no extraction directory available for addon: %s", addonName)
}

// InstallAddonFromGitHub handles GitHub-based addon installation
func InstallAddonFromGitHub(app *DdevApp, addonName, requestedVersion string, verbose bool) error {
	// Parse owner/repo from addonName
	parts := strings.Split(addonName, "/")
	if len(parts) != 2 {
		return fmt.Errorf("invalid addon name format, expected 'owner/repo': %s", addonName)
	}

	owner := parts[0]
	repo := parts[1]

	// Check for test addon magic in test context
	if owner == "test" {
		testDir := os.Getenv("DDEV_ADDON_TEST_DIR")
		if testDir != "" {
			testAddonPath := filepath.Join(testDir, repo)
			if fileutil.IsDirectory(testAddonPath) {
				if verbose {
					util.Success("Using test addon from: %s", testAddonPath)
				}
				return InstallAddonFromDirectory(app, testAddonPath, addonName, "test", verbose)
			}
			// If not found in test fixtures, fall through to GitHub
			if verbose {
				util.Warning("Test addon %s not found in %s, falling back to GitHub", repo, testAddonPath)
			}
		}
	}

	// Get tarball URL with registry fallback
	tarballURL, downloadedRelease, err := GetAddonTarballURL(addonName, requestedVersion, false, 0)
	if err != nil {
		return err
	}

	// Download and install
	return InstallAddonFromTarball(app, tarballURL, downloadedRelease, addonName, verbose)
}

// InstallAddonFromDirectory handles installation from a local directory
func InstallAddonFromDirectory(app *DdevApp, extractedDir, repository, version string, verbose bool) error {
	// Parse install.yaml
	yamlFile := filepath.Join(extractedDir, "install.yaml")
	yamlContent, err := fileutil.ReadFileIntoString(yamlFile)
	if err != nil {
		return fmt.Errorf("unable to read %v: %v", yamlFile, err)
	}
	var s InstallDesc
	err = yaml.Unmarshal([]byte(yamlContent), &s)
	if err != nil {
		return fmt.Errorf("unable to parse %v: %v", yamlFile, err)
	}

	// Check version constraint
	if s.DdevVersionConstraint != "" {
		err := CheckDdevVersionConstraint(s.DdevVersionConstraint, fmt.Sprintf("Unable to install the '%s' add-on", s.Name), "")
		if err != nil {
			return err
		}
	}

	// Install dependencies - dependencies must be GitHub owner/repo format or URLs
	if len(s.Dependencies) > 0 {
		// Validate dependencies are in supported formats
		for _, dep := range s.Dependencies {
			dep = strings.TrimSpace(dep)
			if dep == "" {
				continue
			}
			// Check if it's a URL
			if strings.HasPrefix(dep, "http://") || strings.HasPrefix(dep, "https://") {
				continue // URLs are supported
			}
			// Check if it's GitHub owner/repo format
			if IsGithubRef(dep) {
				continue // GitHub owner/repo format is supported
			}
			// Everything else is not supported
			return fmt.Errorf("unsupported dependency format in install.yaml: '%s' - only GitHub owner/repo format (e.g., 'ddev/ddev-redis') and URLs are supported", dep)
		}
		err = InstallDependencies(app, s.Dependencies, verbose)
		if err != nil {
			return fmt.Errorf("unable to install dependencies for '%s': %v", s.Name, err)
		}
	}

	// Run pre-install actions
	if len(s.PreInstallActions) > 0 {
		util.Success("\nExecuting pre-install actions:")
	}
	for i, action := range s.PreInstallActions {
		err = ProcessAddonAction(action, s, app, verbose)
		if err != nil {
			desc := GetAddonDdevDescription(action)
			if !verbose {
				return fmt.Errorf("could not process pre-install action (%d) '%s'", i, desc)
			} else {
				return fmt.Errorf("could not process pre-install action (%d) '%s'; error=%v\n action=%s", i, desc, err, action)
			}
		}
	}

	// Install project files
	if len(s.ProjectFiles) > 0 {
		util.Success("\nInstalling project-level components:")
	}

	projectFiles, err := fileutil.ExpandFilesAndDirectories(extractedDir, s.ProjectFiles)
	if err != nil {
		return fmt.Errorf("unable to expand files and directories: %v", err)
	}
	for _, file := range projectFiles {
		src := filepath.Join(extractedDir, file)
		dest := app.GetConfigPath(file)
		if err = fileutil.CheckSignatureOrNoFile(dest, nodeps.DdevFileSignature); err == nil {
			err = copy.Copy(src, dest)
			if err != nil {
				return fmt.Errorf("unable to copy %v to %v: %v", src, dest, err)
			}
			util.Success("%c %s", '\U0001F44D', file)
		} else {
			util.Warning("NOT overwriting %s. The #ddev-generated signature was not found in the file, so it will not be overwritten. You can remove the file and use ddev add-on get again if you want it to be replaced: %v", dest, err)
		}
	}

	// Install global files
	globalDotDdev := filepath.Join(globalconfig.GetGlobalDdevDir())
	if len(s.GlobalFiles) > 0 {
		util.Success("\nInstalling global components:")
	}

	globalFiles, err := fileutil.ExpandFilesAndDirectories(extractedDir, s.GlobalFiles)
	if err != nil {
		return fmt.Errorf("unable to expand global files and directories: %v", err)
	}
	for _, file := range globalFiles {
		src := filepath.Join(extractedDir, file)
		dest := filepath.Join(globalDotDdev, file)

		// If the file existed and had #ddev-generated OR if it did not exist, copy it in.
		if err = fileutil.CheckSignatureOrNoFile(dest, nodeps.DdevFileSignature); err == nil {
			err = copy.Copy(src, dest)
			if err != nil {
				return fmt.Errorf("unable to copy %v to %v: %v", src, dest, err)
			}
			util.Success("%c %s", '\U0001F44D', file)
		} else {
			util.Warning("NOT overwriting %s. The #ddev-generated signature was not found in the file, so it will not be overwritten. You can remove the file and use ddev add-on get again if you want it to be replaced: %v", dest, err)
		}
	}

	// Change to project directory for post-install actions
	origDir, _ := os.Getwd()
	defer func() {
		err = os.Chdir(origDir)
		if err != nil {
			util.Warning("Unable to chdir back to %v: %v", origDir, err)
		}
	}()

	err = os.Chdir(app.GetConfigPath(""))
	if err != nil {
		return fmt.Errorf("unable to chdir to %v: %v", app.GetConfigPath(""), err)
	}

	// Run post-install actions
	if len(s.PostInstallActions) > 0 {
		util.Success("\nExecuting post-install actions:")
	}
	for i, action := range s.PostInstallActions {
		err = ProcessAddonAction(action, s, app, verbose)
		if err != nil {
			desc := GetAddonDdevDescription(action)
			if !verbose {
				return fmt.Errorf("could not process post-install action (%d) '%s'", i, desc)
			} else {
				return fmt.Errorf("could not process post-install action (%d) '%s'; error=%v\n action=%s", i, desc, err, action)
			}
		}
	}

	// Clean up temporary configuration files created for PHP actions
	err = app.CleanupConfigurationFiles()
	if err != nil {
		util.Warning("Unable to clean up temporary configuration files: %v", err)
	}

	// Create manifest file for tracking this installation
	err = createAddonManifest(app, s.Name, repository, version, s)
	if err != nil {
		return fmt.Errorf("failed to create addon manifest: %v", err)
	}

	util.Success("Successfully installed %s from directory", s.Name)
	return nil
}

// createAddonManifest creates a manifest file for tracking addon installation
func createAddonManifest(app *DdevApp, addonName, repository, version string, desc InstallDesc) error {
	manifest := AddonManifest{
		Name:           addonName,
		Repository:     repository,
		Version:        version,
		Dependencies:   desc.Dependencies,
		InstallDate:    time.Now().Format(time.RFC3339),
		ProjectFiles:   desc.ProjectFiles,
		GlobalFiles:    desc.GlobalFiles,
		RemovalActions: desc.RemovalActions,
	}

	manifestFile := app.GetConfigPath(fmt.Sprintf("%s/%s/manifest.yaml", AddonMetadataDir, addonName))
	manifestData, err := yaml.Marshal(manifest)
	if err != nil {
		return fmt.Errorf("error marshaling manifest data: %v", err)
	}

	err = os.MkdirAll(filepath.Dir(manifestFile), 0755)
	if err != nil {
		return fmt.Errorf("error creating manifest directory: %v", err)
	}

	err = os.WriteFile(manifestFile, manifestData, 0644)
	if err != nil {
		return fmt.Errorf("error writing manifest file: %v", err)
	}

	return nil
}

// InstallAddonFromTarball handles complete installation process for tarball-based addons
func InstallAddonFromTarball(app *DdevApp, tarballURL, downloadedRelease, repository string, verbose bool) error {
	// Extract tarball
	extractedDir, cleanup, err := archive.DownloadAndExtractTarball(tarballURL, true)
	if err != nil {
		return fmt.Errorf("unable to download %v: %v", tarballURL, err)
	}
	defer cleanup()

	// Use the directory installation method for complete processing
	return InstallAddonFromDirectory(app, extractedDir, repository, downloadedRelease, verbose)
}

// ProcessRuntimeDependencies looks for a runtime dependency file generated during
// pre/post install actions and installs any dependencies listed. The file is
// expected at .ddev/.runtime-deps-<addonName>. It is removed after processing.
func ProcessRuntimeDependencies(app *DdevApp, addonName string, verbose bool) error {
	runtimeDepsFile := app.GetConfigPath(".runtime-deps-" + addonName)

	deps, err := ParseRuntimeDependencies(runtimeDepsFile)
	if err != nil {
		return fmt.Errorf("unable to parse runtime dependencies file %s: %v", runtimeDepsFile, err)
	}
	if len(deps) == 0 {
		return nil
	}

	util.Success("Installing runtime dependencies")

	// Validate that runtime dependencies are in supported formats
	for _, d := range deps {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		// Check if it's a URL
		if strings.HasPrefix(d, "http://") || strings.HasPrefix(d, "https://") {
			continue // URLs are supported
		}
		// Check if it's GitHub owner/repo format
		if IsGithubRef(d) {
			continue // GitHub owner/repo format is supported
		}
		// Everything else is not supported
		return fmt.Errorf("unsupported dependency format in runtime-deps file: '%s' - only GitHub owner/repo format (e.g., 'ddev/ddev-redis') and URLs are supported", d)
	}
	resolved := deps

	if err := InstallDependencies(app, resolved, verbose); err != nil {
		return err
	}

	_ = os.Remove(runtimeDepsFile)
	return nil
}

// IsGithubRef reports whether the string looks like a GitHub owner/repo reference.
// Heuristics:
// - exactly one forward slash
// - does not start with '.'
// - contains no dots anywhere (to avoid paths/files like foo/bar.txt)
// - does not contain OS-specific path separators (like '\\' on Windows)
// - excludes anything that looks like a URL (contains "://") or git@ scp-like refs
func IsGithubRef(s string) bool {
	ss := strings.TrimSpace(s)
	if ss == "" {
		return false
	}
	if strings.Contains(ss, "://") || strings.HasPrefix(ss, "git@") {
		return false
	}
	if os.PathSeparator != '/' && strings.ContainsRune(ss, os.PathSeparator) {
		return false
	}
	parts := strings.Split(ss, "/")
	if len(parts) != 2 {
		return false
	}
	if strings.HasPrefix(ss, ".") {
		return false
	}
	if strings.Contains(ss, ".") {
		return false
	}
	return true
}

// GatherAllManifests searches for all addon manifests and presents the result
// as a map of various names to manifest data
func GatherAllManifests(app *DdevApp) (map[string]AddonManifest, error) {
	metadataDir := app.GetConfigPath(AddonMetadataDir)
	allManifests := make(map[string]AddonManifest)
	err := os.MkdirAll(metadataDir, 0755)
	if err != nil {
		return nil, err
	}

	dirs, err := fileutil.ListFilesInDirFullPath(metadataDir, false)
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if !fileutil.IsDirectory(d) {
			continue
		}

		mPath := filepath.Join(d, "manifest.yaml")
		manifestString, err := fileutil.ReadFileIntoString(mPath)
		if err != nil {
			return nil, err
		}
		var manifestData = &AddonManifest{}
		err = yaml.Unmarshal([]byte(manifestString), manifestData)
		if err != nil {
			return nil, fmt.Errorf("error unmarshalling manifest data: %v", err)
		}
		allManifests[manifestData.Name] = *manifestData
		allManifests[manifestData.Repository] = *manifestData

		pathParts := strings.Split(manifestData.Repository, "/")
		if len(pathParts) > 1 {
			shortRepo := pathParts[len(pathParts)-1]
			allManifests[shortRepo] = *manifestData
		}
	}
	return allManifests, nil
}
