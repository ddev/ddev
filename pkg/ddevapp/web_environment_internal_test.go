package ddevapp

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

// TestWebEnvironmentRendering tests what each web_environment entry becomes
// in the rendered compose YAML. Today an entry is put in double quotes as
// written, so YAML reads its escapes, see #8099.
func TestWebEnvironmentRendering(t *testing.T) {
	t.Setenv("DDEV_XDG_CONFIG_HOME", t.TempDir())
	testCases := []struct {
		entry, want string
		// invalid is true when the entry makes the compose YAML invalid
		invalid bool
	}{
		{entry: "PASSWORD=p3s6v9y$$B?E(H+MbQeT)", want: "PASSWORD=p3s6v9y$$B?E(H+MbQeT)"},
		{entry: "INTERPOLATED=${DDEV_SITENAME}", want: "INTERPOLATED=${DDEV_SITENAME}"},
		{entry: "SYMBOLS=<a & b> #not-a-comment: {x}", want: "SYMBOLS=<a & b> #not-a-comment: {x}"},
		{entry: "TEMPLATE={{ .Name }}", want: "TEMPLATE={{ .Name }}"},
		{entry: "SQUOTE=it's", want: "SQUOTE=it's"},
		{entry: "BARE_NAME", want: "BARE_NAME"},
		{entry: "MULTILINE=line1\nline2", want: "MULTILINE=line1 line2"},
		// Escapes written for YAML are read once more, which add-ons such as
		// ddev-selenium-standalone-chrome rely on for JSON values
		{entry: `ESCAPED=say \"hi\"`, want: `ESCAPED=say "hi"`},
		{entry: `ESCAPED_PATH=C:\\Users\\me`, want: `ESCAPED_PATH=C:\Users\me`},
		{entry: `MINK=[\"chrome\", {\"browserName\":\"chrome\"}]`, want: `MINK=["chrome", {"browserName":"chrome"}]`},
		{entry: `QUOTED="clientid"`, invalid: true},
		{entry: `WINDOWS_PATH=C:\Users\me`, invalid: true},
	}
	for _, tc := range testCases {
		app, err := NewApp(t.TempDir(), false)
		require.NoError(t, err)
		app.Name = "web-environment-test"
		app.WebEnvironment = []string{tc.entry}
		rendered, err := app.RenderComposeYAML()
		require.NoError(t, err, "entry=%q", tc.entry)

		var compose struct {
			Services map[string]struct {
				Environment []string `yaml:"environment"`
			} `yaml:"services"`
		}
		err = yaml.Unmarshal([]byte(rendered), &compose)
		if tc.invalid {
			require.Error(t, err, "entry=%q", tc.entry)
			continue
		}
		require.NoError(t, err, "entry=%q", tc.entry)
		require.Contains(t, compose.Services["web"].Environment, tc.want, "entry=%q", tc.entry)
	}
}
