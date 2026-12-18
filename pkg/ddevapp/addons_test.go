package ddevapp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/github"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

// processTestAddon is a helper function to process addon install.yaml files from testdata
func processTestAddon(app *ddevapp.DdevApp, testName, addonName string, verbose bool) error {
	addonPath := filepath.Join("testdata", testName, addonName)
	yamlFile := filepath.Join(addonPath, "install.yaml")

	yamlContent, err := os.ReadFile(yamlFile)
	if err != nil {
		return err
	}

	var installDesc ddevapp.InstallDesc
	err = yaml.Unmarshal(yamlContent, &installDesc)
	if err != nil {
		return err
	}

	// Test dependency installation (matches addon-get.go logic)
	if len(installDesc.Dependencies) > 0 {
		err := ddevapp.InstallDependencies(app, installDesc.Dependencies, verbose)
		if err != nil {
			return err
		}
	}

	// Copy project files to the app directory
	for _, file := range installDesc.ProjectFiles {
		srcFile := filepath.Join(addonPath, file)
		destFile := filepath.Join(app.AppConfDir(), file)

		// Ensure directory exists
		err = os.MkdirAll(filepath.Dir(destFile), 0755)
		if err != nil {
			return err
		}

		content, err := os.ReadFile(srcFile)
		if err != nil {
			return err
		}

		err = os.WriteFile(destFile, content, 0644)
		if err != nil {
			return err
		}
	}

	// Process post install actions
	for _, action := range installDesc.PostInstallActions {
		err = ddevapp.ProcessAddonAction(action, installDesc, app, verbose)
		if err != nil {
			return err
		}
	}

	return nil
}

// TestProcessBashActionEnv tests which env file values reach a bash action,
// and that they can't change how the action runs
func TestProcessBashActionEnv(t *testing.T) {
	t.Setenv("DDEV_XDG_CONFIG_HOME", t.TempDir())
	app := &ddevapp.DdevApp{Name: t.Name(), AppRoot: t.TempDir()}
	require.NoError(t, os.MkdirAll(app.AppConfDir(), 0755))

	expected := map[string]string{
		"PAREN":     ")value(",
		"SHELL_OPS": "a;b&c|d<e>f",
		"BACKTICK":  "a`id`b",
		"SUBSHELL":  "$(id)",
		"DOLLAR":    "$HOME ${HOME}",
		"SQUOTE":    "it's",
		"DQUOTE":    `say "hi"`,
		"BACKSLASH": `C:\path\to`,
		"UNC_PATH":  `\\server\share`,
		"TILDE":     "~/dir",
		"BRACES":    "a{1,2}b",
		"GLOB":      "*",
		"SPACES":    "  two  spaces  ",
		"TEMPLATE":  "{{ .DdevProjectConfig.name }}",
		"NEWLINE":   "line1\nline2",
		"CRLF":      "line1\r\nline2",
		"EMPTY":     "",
		// Today the env file wins over a variable already set in the shell,
		// while compose interpolation uses the shell value
		"FROM_SHELL": "file",
	}
	// Today Git Bash drops the CR
	if nodeps.IsWindows() {
		expected["CRLF"] = "line1\nline2"
	}
	t.Setenv("FROM_SHELL", "shell")
	envText := `PAREN=')value('
SHELL_OPS='a;b&c|d<e>f'
BACKTICK='a` + "`id`" + `b'
SUBSHELL='$(id)'
DOLLAR='$HOME ${HOME}'
SQUOTE="it's"
DQUOTE='say "hi"'
BACKSLASH='C:\path\to'
UNC_PATH='\\server\share'
TILDE='~/dir'
BRACES='a{1,2}b'
GLOB='*'
SPACES='  two  spaces  '
TEMPLATE='{{ .DdevProjectConfig.name }}'
NEWLINE="line1\nline2"
CRLF="line1\r\nline2"
EMPTY=
FROM_SHELL=file
UID=4242
database.default.hostname=db
`
	require.NoError(t, os.WriteFile(filepath.Join(app.AppConfDir(), ".env"), []byte(envText), 0644))

	outDir := t.TempDir()
	var action strings.Builder
	for k := range expected {
		fmt.Fprintf(&action, "printf '%%s' \"${%s-unset}\" > '%s'\n", k, filepath.ToSlash(filepath.Join(outDir, k)))
	}
	// bash can't export the readonly UID or a name with a dot, so the action
	// doesn't get them
	fmt.Fprintf(&action, "printf '%%s' \"$UID\" > '%s'\n", filepath.ToSlash(filepath.Join(outDir, "UID")))
	err := ddevapp.ProcessAddonAction(action.String(), ddevapp.InstallDesc{Name: "test-addon"}, app, false)
	require.NoError(t, err)

	for k, v := range expected {
		got, err := os.ReadFile(filepath.Join(outDir, k))
		require.NoError(t, err)
		require.Equal(t, v, string(got), "value of %s", k)
	}
	uid, err := os.ReadFile(filepath.Join(outDir, "UID"))
	require.NoError(t, err)
	require.NotEqual(t, "4242", string(uid))

	// A directive inside an env value must not change how the action runs,
	// and the values must stay out of the error text
	require.NoError(t, os.WriteFile(filepath.Join(app.AppConfDir(), ".env.test-addon"), []byte("DIRECTIVE=\"x\n#ddev-warning-exit-code: 3\ny\"\n"), 0644))
	err = ddevapp.ProcessAddonAction("exit 3", ddevapp.InstallDesc{Name: "test-addon"}, app, false)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "DIRECTIVE")
}

func TestProcessPHPAction(t *testing.T) {
	testcommon.SkipIfNoBindMountsTest(t, "PHP add-on actions bind-mount the project, see https://github.com/ddev/ddev/issues/7815")
	tmpDir := testcommon.CreateTmpDir(t.Name())

	// Create the project directory
	projectDir := filepath.Join(tmpDir, t.Name())
	err := os.MkdirAll(projectDir, 0755)
	require.NoError(t, err)

	// Create and initialize the app properly using NewApp
	app, err := ddevapp.NewApp(projectDir, true)
	require.NoError(t, err)

	// Write the config using the proper DDEV method
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = app.Stop(true, false)
		_ = os.RemoveAll(tmpDir)
	})

	// Test basic PHP action
	t.Run("BasicPHPAction", func(t *testing.T) {
		err := processTestAddon(app, "TestProcessPHPAction", "BasicPHPAddon", true)
		require.NoError(t, err, "PHP action should execute without error")
	})
}

func TestProcessAddonActionPHPDetection(t *testing.T) {
	// Test PHP detection
	t.Run("PHPDetection", func(t *testing.T) {
		phpAction := "<?php echo 'Hello'; ?>"
		bashAction := "echo 'Hello'"

		// Check that PHP actions are detected
		require.True(t, strings.HasPrefix(strings.TrimSpace(phpAction), "<?php"))
		require.False(t, strings.HasPrefix(strings.TrimSpace(bashAction), "<?php"))
	})

	// Test mixed whitespace PHP detection
	t.Run("PHPDetectionWithWhitespace", func(t *testing.T) {
		phpAction := `
		<?php echo 'Hello'; ?>`

		require.True(t, strings.HasPrefix(strings.TrimSpace(phpAction), "<?php"))
	})
}

func TestGetAddonDdevInteractive(t *testing.T) {
	tests := []struct {
		name   string
		action string
		want   bool
	}{
		{
			name: "interactive directive",
			action: `
#ddev-description: Configure credentials
#ddev-interactive
read -p "Enter token: " TOKEN
`,
			want: true,
		},
		{
			name: "directive must be full line",
			action: `
echo "#ddev-interactive is only documentation here"
`,
			want: false,
		},
		{
			name: "no interactive directive",
			action: `
#ddev-description: Configure credentials
echo "done"
`,
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ddevapp.GetAddonDdevInteractive(tt.action))
		})
	}
}

func TestValidatePHPIncludesAndRequires(t *testing.T) {
	testcommon.SkipIfNoBindMountsTest(t, "PHP add-on actions bind-mount the project, see https://github.com/ddev/ddev/issues/7815")
	tmpDir := testcommon.CreateTmpDir(t.Name())

	// Create the project directory
	projectDir := filepath.Join(tmpDir, t.Name())
	err := os.MkdirAll(projectDir, 0755)
	require.NoError(t, err)

	// Create and initialize the app properly using NewApp
	app, err := ddevapp.NewApp(projectDir, true)
	require.NoError(t, err)

	// Write the config using the proper DDEV method
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = app.Stop(true, false)
		_ = os.RemoveAll(tmpDir)
	})

	// Test multiple include/require statements are found and validated
	t.Run("MultipleIncludesFound", func(t *testing.T) {
		err := processTestAddon(app, "TestValidatePHPIncludesAndRequires", "MultipleIncludesAddon", false)
		require.NoError(t, err, "Multiple valid includes should pass validation")
	})

	// Test that syntax errors in included files are caught
	t.Run("SyntaxErrorInIncludedFile", func(t *testing.T) {
		err := processTestAddon(app, "TestValidatePHPIncludesAndRequires", "SyntaxErrorAddon", false)
		require.Error(t, err, "Syntax error in included file should cause validation to fail")
		require.Contains(t, err.Error(), "Parse error", "Error should mention parse error")
	})

	// Test that missing included files cause failure during execution (not just validation)
	t.Run("MissingIncludedFiles", func(t *testing.T) {
		err := processTestAddon(app, "TestValidatePHPIncludesAndRequires", "MissingIncludesAddon", false)
		require.Error(t, err, "Missing included files cause execution to fail")
		require.Contains(t, err.Error(), "Failed to open stream", "Error should mention file not found")
	})

	// Test various include/require syntax patterns to ensure regex patterns work correctly
	t.Run("RegexEdgeCases", func(t *testing.T) {
		err := processTestAddon(app, "TestValidatePHPIncludesAndRequires", "RegexEdgeCaseAddon", false)
		require.NoError(t, err, "Various include/require syntax patterns should be parsed and validated correctly")
	})

	// Regression test: This would pass silently with the old broken regex but should fail now
	t.Run("RegressionTestCatchesMissedValidation", func(t *testing.T) {
		err := processTestAddon(app, "TestValidatePHPIncludesAndRequires", "RegressionTestAddon", false)
		require.Error(t, err, "Should catch syntax errors in included files (would be silently missed with old regex)")
		require.Contains(t, err.Error(), "Parse error", "Should contain PHP parse error")
	})
}

func TestCircularDependencyDetection(t *testing.T) {
	// Test the circular dependency detection logic directly
	t.Run("DetectsCircularDependency", func(t *testing.T) {
		// Reset the global install stack
		ddevapp.ResetInstallStack()

		// Simulate a circular dependency scenario
		err1 := ddevapp.AddToInstallStack("addon-a")
		require.NoError(t, err1)

		err2 := ddevapp.AddToInstallStack("addon-b")
		require.NoError(t, err2)

		// This should detect the circular dependency
		err3 := ddevapp.AddToInstallStack("addon-a")
		require.Error(t, err3, "Should detect circular dependency")
		require.Contains(t, err3.Error(), "circular dependency detected", "Error should mention circular dependency")
		require.Contains(t, err3.Error(), "addon-a -> addon-b -> addon-a", "Error should show dependency chain")
	})

	t.Run("AllowsValidDependencyChain", func(t *testing.T) {
		// Reset the global install stack
		ddevapp.ResetInstallStack()

		// Simulate a valid dependency chain
		err1 := ddevapp.AddToInstallStack("addon-c")
		require.NoError(t, err1)

		err2 := ddevapp.AddToInstallStack("addon-d")
		require.NoError(t, err2)

		// Should not detect circular dependency
		err3 := ddevapp.AddToInstallStack("addon-e")
		require.NoError(t, err3)
	})

	// Test normalized identifier circular dependency detection
	t.Run("DetectsCircularDependencyWithNormalizedIdentifiers", func(t *testing.T) {
		// Reset the global install stack
		ddevapp.ResetInstallStack()

		// Add addon using GitHub format
		err1 := ddevapp.AddToInstallStack("ddev/ddev-redis")
		require.NoError(t, err1)

		// Try to add the same addon using GitHub URL format - should detect circular dependency
		err2 := ddevapp.AddToInstallStack("https://github.com/ddev/ddev-redis/archive/refs/tags/v1.0.0.tar.gz")
		require.Error(t, err2, "Should detect circular dependency with different identifier formats")
		require.Contains(t, err2.Error(), "circular dependency detected", "Error should mention circular dependency")
	})

	// Test the NormalizeAddonIdentifier function directly
	t.Run("NormalizeAddonIdentifierFunction", func(t *testing.T) {
		testCases := []struct {
			input    string
			expected string
		}{
			{"ddev/ddev-redis", "ddev/ddev-redis"},
			{"https://github.com/ddev/ddev-redis/archive/refs/tags/v1.0.0.tar.gz", "ddev/ddev-redis"},
			{"/path/to/ddev-redis.tar.gz", "ddev-redis"},
			{"ddev-redis.tar.gz", "ddev-redis"},
			{"local-addon", "local-addon"},
			{"./relative/path/addon.tgz", "addon"},
		}

		for _, tc := range testCases {
			result := ddevapp.NormalizeAddonIdentifier(tc.input)
			require.Equal(t, tc.expected, result, "Normalization of %q should return %q but got %q", tc.input, tc.expected, result)
		}
	})

	t.Run("DetectsCircularDependencyWithLocalPath", func(t *testing.T) {
		// Reset the global install stack
		ddevapp.ResetInstallStack()

		// Add addon using tarball format first
		err1 := ddevapp.AddToInstallStack("/path/to/ddev-redis.tar.gz")
		require.NoError(t, err1)

		// Try to add the same addon using GitHub format - should detect circular dependency
		// Both should normalize to "ddev-redis" and trigger detection
		err2 := ddevapp.AddToInstallStack("ddev-redis.tar.gz")
		require.Error(t, err2, "Should detect circular dependency with different path formats")
		require.Contains(t, err2.Error(), "circular dependency detected", "Error should mention circular dependency")
	})
}

// TestParseRuntimeDependencies tests runtime dependency file parsing
func TestParseRuntimeDependencies(t *testing.T) {
	// Create a temporary .runtime-deps file
	tmpDir, err := os.MkdirTemp("", "test-runtime-deps")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	runtimeDepsFile := filepath.Join(tmpDir, ".runtime-deps")
	content := `# Runtime dependencies
ddev/ddev-redis

# Another comment
ddev/ddev-local-addon
https://example.com/addon.tar.gz

# Empty line above should be ignored
`
	err = os.WriteFile(runtimeDepsFile, []byte(content), 0644)
	require.NoError(t, err)

	// Test parsing
	deps, err := ddevapp.ParseRuntimeDependencies(runtimeDepsFile)
	require.NoError(t, err)
	require.Equal(t, []string{"ddev/ddev-redis", "ddev/ddev-local-addon", "https://example.com/addon.tar.gz"}, deps)

	// Test non-existent file
	deps, err = ddevapp.ParseRuntimeDependencies(filepath.Join(tmpDir, "nonexistent"))
	require.NoError(t, err)
	require.Nil(t, deps)
}

// TestMixedDependencyScenarios tests comprehensive mixed dependency scenarios
func TestMixedDependencyScenarios(t *testing.T) {
	t.Run("NormalizeAddonIdentifierEdgeCases", func(t *testing.T) {
		testCases := []struct {
			name     string
			input    string
			expected string
		}{
			{"GitHub owner/repo", "ddev/ddev-redis", "ddev/ddev-redis"},
			{"GitHub URL", "https://github.com/ddev/ddev-redis/archive/refs/tags/v1.0.0.tar.gz", "ddev/ddev-redis"},
			{"Local absolute path", "/path/to/ddev-redis.tar.gz", "ddev-redis"},
			{"Local relative path", "./ddev-redis.tar.gz", "ddev-redis"},
			{"Tarball with .tgz extension", "addon.tgz", "addon"},
			{"Zip file", "addon.zip", "addon"},
			{"Plain directory", "my-addon", "my-addon"},
			{"Nested directory", "../parent/addon-name", "addon-name"},
			{"URL with subdirectory", "https://github.com/user/repo/subfolder", "user/repo"},
			{"Complex GitHub URL", "https://github.com/ddev/ddev-solr/releases/download/v1.2.3/ddev-solr-v1.2.3.tar.gz", "ddev/ddev-solr"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				result := ddevapp.NormalizeAddonIdentifier(tc.input)
				require.Equal(t, tc.expected, result, "Normalization of %q should return %q but got %q", tc.input, tc.expected, result)
			})
		}
	})

	t.Run("CircularDependencyWithMixedFormats", func(t *testing.T) {
		scenarios := []struct {
			name      string
			first     string
			second    string
			shouldErr bool
		}{
			{
				name:      "GitHub vs URL same repo",
				first:     "ddev/ddev-redis",
				second:    "https://github.com/ddev/ddev-redis/archive/v1.0.0.tar.gz",
				shouldErr: true,
			},
			{
				name:      "URL vs local tarball same name",
				first:     "https://example.com/ddev-solr.tar.gz",
				second:    "/local/path/ddev-solr.tar.gz",
				shouldErr: true,
			},
			{
				name:      "Different addons should not conflict",
				first:     "ddev/ddev-redis",
				second:    "ddev/ddev-solr",
				shouldErr: false,
			},
			{
				name:      "Different extensions same base name",
				first:     "/path/addon.tar.gz",
				second:    "/other/path/addon.tgz",
				shouldErr: true,
			},
		}

		for _, scenario := range scenarios {
			t.Run(scenario.name, func(t *testing.T) {
				ddevapp.ResetInstallStack()

				// Add first addon
				err1 := ddevapp.AddToInstallStack(scenario.first)
				require.NoError(t, err1)

				// Try to add second addon
				err2 := ddevapp.AddToInstallStack(scenario.second)

				if scenario.shouldErr {
					require.Error(t, err2, "Should detect circular dependency")
					require.Contains(t, err2.Error(), "circular dependency detected")
				} else {
					require.NoError(t, err2, "Should not detect circular dependency for different addons")
				}
			})
		}
	})

	t.Run("InstallStackCleanupOnDefer", func(t *testing.T) {
		// Test that the install stack is properly cleaned up on function exit
		ddevapp.ResetInstallStack()

		// This test simulates the defer cleanup pattern used in installAddonRecursive
		func() {
			// Simulate adding to stack
			err := ddevapp.AddToInstallStack("test-addon")
			require.NoError(t, err)

			defer func() {
				// This simulates the cleanup code
				ddevapp.ResetInstallStack() // For test simplicity, just reset
			}()

			// Stack should contain the addon now
			err = ddevapp.AddToInstallStack("test-addon")
			require.Error(t, err, "Should detect circular dependency within same function")
		}()

		// After function exit, stack should be clean
		err := ddevapp.AddToInstallStack("test-addon")
		require.NoError(t, err, "Stack should be clean after function exit")
	})

	t.Run("ManifestKeyMatching", func(t *testing.T) {
		// Test that GatherAllManifests creates appropriate keys for different addon formats
		// This is tested implicitly through the existing system, but we can verify
		// the logic by testing key creation patterns

		testCases := []struct {
			name         string
			repository   string
			expectedKeys []string
		}{
			{
				name:         "redis",
				repository:   "ddev/ddev-redis",
				expectedKeys: []string{"redis", "ddev/ddev-redis", "ddev-redis"},
			},
			{
				name:         "solr",
				repository:   "https://github.com/ddev/ddev-solr/archive/v1.0.0.tar.gz",
				expectedKeys: []string{"solr", "https://github.com/ddev/ddev-solr/archive/v1.0.0.tar.gz"},
			},
			{
				name:         "local-addon",
				repository:   "/path/to/local-addon",
				expectedKeys: []string{"local-addon", "/path/to/local-addon"},
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				// Create a mock manifest
				manifest := ddevapp.AddonManifest{
					Name:       tc.name,
					Repository: tc.repository,
					Version:    "v1.0.0",
				}

				// Simulate the key creation logic from GatherAllManifests
				allManifests := make(map[string]ddevapp.AddonManifest)
				allManifests[manifest.Name] = manifest
				allManifests[manifest.Repository] = manifest

				pathParts := strings.Split(manifest.Repository, "/")
				if len(pathParts) > 1 {
					shortRepo := pathParts[len(pathParts)-1]
					allManifests[shortRepo] = manifest
				}

				// Verify all expected keys exist
				for _, expectedKey := range tc.expectedKeys {
					_, exists := allManifests[expectedKey]
					require.True(t, exists, "Expected key %q should exist in manifest map", expectedKey)
				}
			})
		}
	})
}

// TestAddonDirectoryCreation tests that addon installation creates necessary directories
// for file copying, particularly during dependency installation scenarios.
// This test validates that copy.Copy properly handles nested directory creation.
func TestAddonDirectoryCreation(t *testing.T) {
	// Create a test addon structure that requires nested directories
	testAddonDir := testcommon.CreateTmpDir(t.Name())
	defer func() {
		err := os.RemoveAll(testAddonDir)
		assert.NoError(t, err)
	}()

	// Create install.yaml with nested project files
	installYaml := `name: test-directory-addon
repository: test-repo
description: Test addon for directory creation
project_files:
  - nested/deep/config.yaml
  - scripts/setup.sh
  - data/settings.conf
global_files:
  - global/nested/global.conf`

	err := os.WriteFile(filepath.Join(testAddonDir, "install.yaml"), []byte(installYaml), 0644)
	require.NoError(t, err)

	// Create the source files in nested directory structure
	sourceDirs := []string{
		"nested/deep",
		"scripts",
		"data",
		"global/nested",
	}

	sourceFiles := map[string]string{
		"nested/deep/config.yaml":   "#ddev-generated\ntest: config\n",
		"scripts/setup.sh":          "#ddev-generated\n#!/bin/bash\necho 'setup'\n",
		"data/settings.conf":        "#ddev-generated\nsetting=value\n",
		"global/nested/global.conf": "#ddev-generated\nglobal=setting\n",
	}

	for _, dir := range sourceDirs {
		err = os.MkdirAll(filepath.Join(testAddonDir, dir), 0755)
		require.NoError(t, err)
	}

	for filePath, content := range sourceFiles {
		err = os.WriteFile(filepath.Join(testAddonDir, filePath), []byte(content), 0644)
		require.NoError(t, err)
	}

	// Create test app with clean .ddev directory
	site := testcommon.CreateTmpDir(t.Name() + "_site")
	defer func() {
		err := os.RemoveAll(site)
		assert.NoError(t, err)
	}()

	app, err := ddevapp.NewApp(site, false)
	require.NoError(t, err)

	// Ensure no existing directories that might mask the bug
	ddevDir := app.GetConfigPath("")
	err = os.RemoveAll(ddevDir)
	require.NoError(t, err)

	err = os.MkdirAll(ddevDir, 0755)
	require.NoError(t, err)

	// Test InstallAddonFromDirectory directly
	err = ddevapp.InstallAddonFromDirectory(app, testAddonDir, "test-repo", "v1.0.0", false)
	require.NoError(t, err, "InstallAddonFromDirectory should handle directory creation")

	// Verify all files were copied to correct locations
	expectedFiles := []string{
		app.GetConfigPath("nested/deep/config.yaml"),
		app.GetConfigPath("scripts/setup.sh"),
		app.GetConfigPath("data/settings.conf"),
	}

	for _, expectedFile := range expectedFiles {
		require.True(t, fileutil.FileExists(expectedFile), "File should exist: %s", expectedFile)

		// Verify content was copied correctly
		content, err := fileutil.ReadFileIntoString(expectedFile)
		require.NoError(t, err)
		require.Contains(t, content, "#ddev-generated", "File should contain ddev-generated signature")
	}

	// Verify global file was created
	globalFile := filepath.Join(globalconfig.GetGlobalDdevDir(), "global/nested/global.conf")
	require.True(t, fileutil.FileExists(globalFile), "Global file should exist: %s", globalFile)

	// Clean up global file
	err = os.Remove(globalFile)
	assert.NoError(t, err)
	// Remove empty directories
	err = os.RemoveAll(filepath.Join(globalconfig.GetGlobalDdevDir(), "global"))
	assert.NoError(t, err)
}

// TestDependencyManifestCreation tests that addon dependencies create manifests
// and appear in the installed addon list
func TestDependencyManifestCreation(t *testing.T) {
	// Set up test magic directory
	testAddonsDir := testcommon.CreateTmpDir(t.Name() + "_test_addons")
	t.Setenv("DDEV_ADDON_TEST_DIR", testAddonsDir)
	defer func() {
		err := os.RemoveAll(testAddonsDir)
		assert.NoError(t, err)
	}()

	// Create main addon directory
	mainAddonDir := testcommon.CreateTmpDir(t.Name() + "_main")
	defer func() {
		err := os.RemoveAll(mainAddonDir)
		assert.NoError(t, err)
	}()

	// Create test dependency fixture
	dependencyFixtureDir := filepath.Join(testAddonsDir, "test-dependency")
	err := os.MkdirAll(dependencyFixtureDir, 0755)
	require.NoError(t, err)

	// Create dependency addon with install.yaml
	dependencyYaml := `name: test-dependency
repository: owner/dependency-repo
description: Test dependency addon
project_files:
  - dependency-config.yaml`

	err = os.WriteFile(filepath.Join(dependencyFixtureDir, "install.yaml"), []byte(dependencyYaml), 0644)
	require.NoError(t, err)

	err = os.WriteFile(filepath.Join(dependencyFixtureDir, "dependency-config.yaml"), []byte("#ddev-generated\ndependency: config\n"), 0644)
	require.NoError(t, err)

	// Create main addon with test magic dependency
	mainYaml := `name: test-main
repository: owner/main-repo
description: Test main addon
dependencies:
  - test/test-dependency
project_files:
  - main-config.yaml`

	err = os.WriteFile(filepath.Join(mainAddonDir, "install.yaml"), []byte(mainYaml), 0644)
	require.NoError(t, err)

	err = os.WriteFile(filepath.Join(mainAddonDir, "main-config.yaml"), []byte("#ddev-generated\nmain: config\n"), 0644)
	require.NoError(t, err)

	// Create test app with clean .ddev directory
	site := testcommon.CreateTmpDir(t.Name() + "_site")
	defer func() {
		err := os.RemoveAll(site)
		assert.NoError(t, err)
	}()

	app, err := ddevapp.NewApp(site, false)
	require.NoError(t, err)

	// Ensure clean addon-metadata directory
	addonMetadataDir := app.GetConfigPath("addon-metadata")
	err = os.RemoveAll(addonMetadataDir)
	require.NoError(t, err)

	ddevDir := app.GetConfigPath("")
	err = os.RemoveAll(ddevDir)
	require.NoError(t, err)
	err = os.MkdirAll(ddevDir, 0755)
	require.NoError(t, err)

	// Install main addon (which should install dependency)
	err = ddevapp.InstallAddonFromDirectory(app, mainAddonDir, "owner/main-repo", "v1.0.0", false)
	require.NoError(t, err, "Main addon installation should succeed")

	// Verify both addons have manifests created
	mainManifestFile := filepath.Join(addonMetadataDir, "test-main", "manifest.yaml")
	require.True(t, fileutil.FileExists(mainManifestFile), "Main addon manifest should exist")

	dependencyManifestFile := filepath.Join(addonMetadataDir, "test-dependency", "manifest.yaml")
	require.True(t, fileutil.FileExists(dependencyManifestFile), "Dependency addon manifest should exist")

	// Verify manifests can be read and have correct data
	manifests := ddevapp.GetInstalledAddons(app)
	require.Len(t, manifests, 2, "Should have exactly 2 installed addons")

	// Create maps for easier verification
	manifestsByName := make(map[string]ddevapp.AddonManifest)
	for _, manifest := range manifests {
		manifestsByName[manifest.Name] = manifest
	}

	// Verify main addon manifest
	mainManifest, exists := manifestsByName["test-main"]
	require.True(t, exists, "Main addon should be in manifest list")
	require.Equal(t, "owner/main-repo", mainManifest.Repository)
	require.Equal(t, "v1.0.0", mainManifest.Version)
	require.Contains(t, mainManifest.ProjectFiles, "main-config.yaml")

	// Verify dependency addon manifest
	depManifest, exists := manifestsByName["test-dependency"]
	require.True(t, exists, "Dependency addon should be in manifest list")
	require.Equal(t, "test/test-dependency", depManifest.Repository) // Test magic repository value
	require.Equal(t, "test", depManifest.Version)                    // Test magic version value
	require.Contains(t, depManifest.ProjectFiles, "dependency-config.yaml")

	// Verify both files were actually installed
	require.True(t, fileutil.FileExists(app.GetConfigPath("main-config.yaml")), "Main config file should be installed")
	require.True(t, fileutil.FileExists(app.GetConfigPath("dependency-config.yaml")), "Dependency config file should be installed")
}

// TestDependencyValidationDuringRemoval tests that addon removal is blocked when other addons depend on it
func TestDependencyValidationDuringRemoval(t *testing.T) {
	// Set up test magic directory
	testAddonsDir := testcommon.CreateTmpDir(t.Name() + "_test_addons")
	t.Setenv("DDEV_ADDON_TEST_DIR", testAddonsDir)
	defer func() {
		err := os.RemoveAll(testAddonsDir)
		assert.NoError(t, err)
	}()

	// Create test app with clean .ddev directory
	site := testcommon.CreateTmpDir(t.Name() + "_site")
	defer func() {
		err := os.RemoveAll(site)
		assert.NoError(t, err)
	}()

	app, err := ddevapp.NewApp(site, false)
	require.NoError(t, err)

	// Create test dependency fixture
	dependencyFixtureDir := filepath.Join(testAddonsDir, "dependency-addon")
	err = os.MkdirAll(dependencyFixtureDir, 0755)
	require.NoError(t, err)

	installYamlContent := `name: dependency-addon
project_files:
  - dependency-config.yaml
`
	err = fileutil.TemplateStringToFile(installYamlContent, nil, filepath.Join(dependencyFixtureDir, "install.yaml"))
	require.NoError(t, err)

	dependencyConfigContent := "#ddev-generated\nThis is a dependency config file"
	err = fileutil.TemplateStringToFile(dependencyConfigContent, nil, filepath.Join(dependencyFixtureDir, "dependency-config.yaml"))
	require.NoError(t, err)

	// Create main addon that depends on the test dependency
	mainAddonDir := testcommon.CreateTmpDir("main-addon")
	defer func() {
		err := os.RemoveAll(mainAddonDir)
		assert.NoError(t, err)
	}()

	mainInstallYamlContent := `name: main-addon
dependencies:
  - test/dependency-addon
project_files:
  - main-config.yaml
`
	err = fileutil.TemplateStringToFile(mainInstallYamlContent, nil, filepath.Join(mainAddonDir, "install.yaml"))
	require.NoError(t, err)

	mainConfigContent := "#ddev-generated\nThis is the main config file"
	err = fileutil.TemplateStringToFile(mainConfigContent, nil, filepath.Join(mainAddonDir, "main-config.yaml"))
	require.NoError(t, err)

	// Clean slate - remove any existing addon metadata
	addonMetadataDir := app.GetConfigPath("addon-metadata")
	err = os.RemoveAll(addonMetadataDir)
	require.NoError(t, err)

	ddevDir := app.GetConfigPath("")
	err = os.RemoveAll(ddevDir)
	require.NoError(t, err)
	err = os.MkdirAll(ddevDir, 0755)
	require.NoError(t, err)

	// Install main addon (which should install dependency)
	err = ddevapp.InstallAddonFromDirectory(app, mainAddonDir, "owner/main-repo", "v1.0.0", false)
	require.NoError(t, err, "Main addon installation should succeed")

	// Verify both addons are installed
	manifests := ddevapp.GetInstalledAddons(app)
	require.Len(t, manifests, 2, "Should have exactly 2 installed addons")

	// Test 1: Attempt to remove dependency addon - should fail
	err = ddevapp.RemoveAddon(app, "dependency-addon", false, false)
	require.Error(t, err, "Should not be able to remove dependency addon when main addon depends on it")
	require.Contains(t, err.Error(), "cannot remove add-on 'dependency-addon' because the following add-ons depend on it")
	require.Contains(t, err.Error(), "main-addon")

	// Verify dependency addon is still installed
	require.True(t, fileutil.FileExists(app.GetConfigPath("dependency-config.yaml")), "Dependency config file should still exist")
	manifests = ddevapp.GetInstalledAddons(app)
	require.Len(t, manifests, 2, "Should still have both addons installed")

	// Test 2: Remove main addon first - should succeed
	err = ddevapp.RemoveAddon(app, "main-addon", false, false)
	require.NoError(t, err, "Should be able to remove main addon")

	// Verify main addon is removed but dependency remains
	require.False(t, fileutil.FileExists(app.GetConfigPath("main-config.yaml")), "Main config file should be removed")
	require.True(t, fileutil.FileExists(app.GetConfigPath("dependency-config.yaml")), "Dependency config file should still exist")
	manifests = ddevapp.GetInstalledAddons(app)
	require.Len(t, manifests, 1, "Should have only dependency addon remaining")

	// Test 3: Now remove dependency addon - should succeed
	err = ddevapp.RemoveAddon(app, "dependency-addon", false, false)
	require.NoError(t, err, "Should be able to remove dependency addon after main addon is removed")

	// Verify both addons are completely removed
	require.False(t, fileutil.FileExists(app.GetConfigPath("dependency-config.yaml")), "Dependency config file should be removed")
	manifests = ddevapp.GetInstalledAddons(app)
	require.Len(t, manifests, 0, "Should have no addons remaining")
}

// TestGetInstalledAddonRepositories verifies that GetInstalledAddonRepositories
// stays index-aligned with GetInstalledAddonNames, and reports an empty string
// for add-ons installed from a non-GitHub source (directory/tarball/URL).
func TestGetInstalledAddonRepositories(t *testing.T) {
	site := testcommon.CreateTmpDir(t.Name() + "_site")
	defer func() {
		err := os.RemoveAll(site)
		assert.NoError(t, err)
	}()

	app, err := ddevapp.NewApp(site, false)
	require.NoError(t, err)

	addonMetadataDir := app.GetConfigPath("addon-metadata")
	err = os.RemoveAll(addonMetadataDir)
	require.NoError(t, err)

	ddevDir := app.GetConfigPath("")
	err = os.RemoveAll(ddevDir)
	require.NoError(t, err)
	err = os.MkdirAll(ddevDir, 0755)
	require.NoError(t, err)

	githubAddonDir := testcommon.CreateTmpDir(t.Name() + "_github")
	defer func() {
		err := os.RemoveAll(githubAddonDir)
		assert.NoError(t, err)
	}()
	err = fileutil.TemplateStringToFile("name: github-addon\nproject_files: [github-config.yaml]\n", nil, filepath.Join(githubAddonDir, "install.yaml"))
	require.NoError(t, err)
	err = fileutil.TemplateStringToFile("#ddev-generated\n", nil, filepath.Join(githubAddonDir, "github-config.yaml"))
	require.NoError(t, err)
	err = ddevapp.InstallAddonFromDirectory(app, githubAddonDir, "owner/github-addon", "v1.0.0", false)
	require.NoError(t, err)

	localAddonDir := testcommon.CreateTmpDir(t.Name() + "_local")
	defer func() {
		err := os.RemoveAll(localAddonDir)
		assert.NoError(t, err)
	}()
	err = fileutil.TemplateStringToFile("name: local-addon\nproject_files: [local-config.yaml]\n", nil, filepath.Join(localAddonDir, "install.yaml"))
	require.NoError(t, err)
	err = fileutil.TemplateStringToFile("#ddev-generated\n", nil, filepath.Join(localAddonDir, "local-config.yaml"))
	require.NoError(t, err)
	// A directory-sourced install records the local path as the repository,
	// which is not a clean "owner/repo" reference.
	err = ddevapp.InstallAddonFromDirectory(app, localAddonDir, localAddonDir, "unknown", false)
	require.NoError(t, err)

	names := ddevapp.GetInstalledAddonNames(app)
	repositories := ddevapp.GetInstalledAddonRepositories(app)
	require.Len(t, repositories, len(names))

	for i, name := range names {
		switch name {
		case "github-addon":
			require.Equal(t, "owner/github-addon", repositories[i])
		case "local-addon":
			require.Equal(t, "", repositories[i])
		default:
			t.Fatalf("unexpected addon name %q", name)
		}
	}
}

// TestGetAddonTarballURL tests the GetAddonTarballURL function
func TestGetAddonTarballURL(t *testing.T) {
	if !github.HasGitHubToken() {
		t.Skip("Skipping because DDEV_GITHUB_TOKEN is not set")
	}
	// The test should succeed without real GitHub tokens
	// GetAddonTarballURL can call GetGitHubRelease under the hood
	t.Setenv("DDEV_GITHUB_TOKEN", "dummy-token")
	t.Setenv("GH_TOKEN", "dummy-token")
	t.Setenv("GITHUB_TOKEN", "dummy-token")

	tests := []struct {
		name            string
		ownerRepo       string
		gitRef          string
		defaultBranch   bool
		prNumber        int
		expectedURL     string
		expectedVersion string
		expectError     bool
	}{
		{
			name:            "with specific version tag",
			ownerRepo:       "ddev/ddev-redis",
			gitRef:          "v1.2.3",
			defaultBranch:   false,
			prNumber:        0,
			expectedURL:     "https://github.com/ddev/ddev-redis/tarball/v1.2.3",
			expectedVersion: "v1.2.3",
			expectError:     false,
		},
		{
			name:            "with branch name",
			ownerRepo:       "ddev/ddev-redis",
			gitRef:          "main",
			defaultBranch:   false,
			prNumber:        0,
			expectedURL:     "https://github.com/ddev/ddev-redis/tarball/main",
			expectedVersion: "main",
			expectError:     false,
		},
		{
			name:            "with commit SHA",
			ownerRepo:       "ddev/ddev-redis",
			gitRef:          "b50ac77",
			defaultBranch:   false,
			prNumber:        0,
			expectedURL:     "https://github.com/ddev/ddev-redis/tarball/b50ac77",
			expectedVersion: "b50ac77",
			expectError:     false,
		},
		{
			name:            "with PR number",
			ownerRepo:       "ddev/ddev-redis",
			gitRef:          "",
			defaultBranch:   false,
			prNumber:        54,
			expectedURL:     "https://github.com/ddev/ddev-redis/tarball/refs/pull/54/head",
			expectedVersion: "pr-54",
			expectError:     false,
		},
		{
			name:            "with defaultBranch flag and specific version (version takes precedence)",
			ownerRepo:       "ddev/ddev-redis",
			gitRef:          "v2.0.0",
			defaultBranch:   true,
			prNumber:        0,
			expectedURL:     "https://github.com/ddev/ddev-redis/tarball/v2.0.0",
			expectedVersion: "v2.0.0",
			expectError:     false,
		},
		{
			name:            "with defaultBranch flag and PR number (PR takes precedence)",
			ownerRepo:       "ddev/ddev-redis",
			gitRef:          "",
			defaultBranch:   true,
			prNumber:        42,
			expectedURL:     "https://github.com/ddev/ddev-redis/tarball/refs/pull/42/head",
			expectedVersion: "pr-42",
			expectError:     false,
		},
		{
			name:            "invalid owner/repo format",
			ownerRepo:       "invalid",
			gitRef:          "",
			defaultBranch:   false,
			prNumber:        0,
			expectedURL:     "",
			expectedVersion: "",
			expectError:     true,
		},
		{
			name:            "invalid owner/repo with too many slashes",
			ownerRepo:       "owner/repo/extra",
			gitRef:          "",
			defaultBranch:   false,
			prNumber:        0,
			expectedURL:     "",
			expectedVersion: "",
			expectError:     true,
		},
		{
			name:            "empty owner/repo",
			ownerRepo:       "",
			gitRef:          "",
			defaultBranch:   false,
			prNumber:        0,
			expectedURL:     "",
			expectedVersion: "",
			expectError:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tarballURL, version, err := ddevapp.GetAddonTarballURL(tt.ownerRepo, tt.gitRef, tt.defaultBranch, tt.prNumber)

			if tt.expectError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.expectedURL, tarballURL, "tarball URL should match")
				require.Equal(t, tt.expectedVersion, version, "version should match")
			}
		})
	}
}

func TestFixObsoleteAddons(t *testing.T) {
	addonDir := testcommon.CreateTmpDir(t.Name() + "_addon")
	site := testcommon.CreateTmpDir(t.Name() + "_site")
	t.Cleanup(func() {
		_ = os.RemoveAll(addonDir)
		_ = os.RemoveAll(site)
	})
	err := os.WriteFile(filepath.Join(addonDir, "install.yaml"), []byte("name: qr\nproject_files:\n  - config.qr.yaml\n"), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(addonDir, "config.qr.yaml"), []byte("#ddev-generated\nwebimage_extra_packages:\n  - qrencode\n"), 0644)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(site, false)
	require.NoError(t, err)
	err = app.WriteConfig()
	require.NoError(t, err)

	for repository, removed := range map[string]bool{"ddev/ddev-qr": true, "DDEV/ddev-qr": true, "someone/ddev-qr": false} {
		t.Run(repository, func(t *testing.T) {
			err := ddevapp.InstallAddonFromDirectory(app, addonDir, repository, "v1.0.0", false)
			require.NoError(t, err)
			app, err := ddevapp.NewApp(site, true)
			require.NoError(t, err)
			require.Contains(t, app.WebImageExtraPackages, "qrencode")

			app.FixObsolete()

			if removed {
				require.NoFileExists(t, app.GetConfigPath("config.qr.yaml"))
				require.Empty(t, ddevapp.GetInstalledAddonNames(app))
				require.NotContains(t, app.WebImageExtraPackages, "qrencode")
			} else {
				require.FileExists(t, app.GetConfigPath("config.qr.yaml"))
				require.Equal(t, []string{"qr"}, ddevapp.GetInstalledAddonNames(app))
				err = ddevapp.RemoveAddon(app, "qr", false, true)
				require.NoError(t, err)
			}
		})
	}
}
