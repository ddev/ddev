package ddevapp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProjectToolsDockerfile(t *testing.T) {
	app, err := NewApp(t.TempDir(), false)
	require.NoError(t, err)
	app.Name = "project-tools-test"
	customDir := app.GetConfigPath("web-build")
	require.NoError(t, os.MkdirAll(customDir, 0755))
	custom := "RUN echo user-customization\n"
	require.NoError(t, os.WriteFile(filepath.Join(customDir, "Dockerfile"), []byte(custom), 0644))

	// Text that appears in the Dockerfile only when the tool is installed
	tools := map[string]string{
		"backdrop-drush": "/var/tmp/backdrop_drush_commands",
		"drush8":         "/usr/local/bin/drush8",
		"laravel":        "/usr/local/bin/laravel",
		"magerun":        "/usr/local/bin/magerun\n",
		"magerun2":       "/usr/local/bin/magerun2\n",
		"shopware-cli":   "/usr/local/bin/shopware-cli",
		"symfony":        "symfony-cli",
		"wp-cli":         "/usr/local/bin/wp-cli",
	}
	cases := []struct {
		projectType string
		want        []string
	}{
		{"backdrop", []string{"drush8", "backdrop-drush"}},
		{"drupal", nil},
		{"drupal6", []string{"drush8"}},
		{"drupal7", []string{"drush8"}},
		{"drupal8", nil},
		{"drupal9", nil},
		{"drupal10", nil},
		{"drupal11", nil},
		{"drupal12", nil},
		{"laravel", []string{"laravel"}},
		{"magento", []string{"magerun"}},
		{"magento2", []string{"magerun2"}},
		{"php", nil},
		{"shopware6", []string{"shopware-cli"}},
		{"symfony", []string{"symfony"}},
		{"wordpress", []string{"wp-cli"}},
		{"wp-bedrock", []string{"wp-cli"}},
	}
	for _, tc := range cases {
		t.Run(tc.projectType, func(t *testing.T) {
			app.Type = tc.projectType
			_, err := app.RenderComposeYAML()
			require.NoError(t, err)
			data, err := os.ReadFile(app.GetConfigPath(".webimageBuild/Dockerfile"))
			require.NoError(t, err)
			content := string(data)
			for name, marker := range tools {
				if slices.Contains(tc.want, name) {
					require.Contains(t, content, marker, name)
					require.Less(t, strings.Index(content, marker), strings.Index(content, custom), name)
				} else {
					require.NotContains(t, content, marker, name)
				}
			}
			require.Contains(t, content, custom)
		})
	}
}
