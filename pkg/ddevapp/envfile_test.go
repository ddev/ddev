package ddevapp_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/testcommon"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEnvValuesInContainerAndPHP tests what a value DDEV writes to an env file
// becomes in the container, in ${VAR} interpolation of a compose file, and in
// the PHP dotenv parsers frameworks use for their own .env
func TestEnvValuesInContainerAndPHP(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	origDir, _ := os.Getwd()
	site := TestSites[0]
	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)
	checkDir := filepath.Join(app.AppRoot, ".envcheck")
	webEnvFile := app.GetConfigPath(".env.web")
	composeFile := app.GetConfigPath("docker-compose.envcheck.yaml")
	t.Cleanup(func() {
		require.NoError(t, app.Stop(true, false))
		_ = os.RemoveAll(checkDir)
		_ = os.Remove(webEnvFile)
		_ = os.Remove(composeFile)
	})

	written := map[string]string{
		"ENVCHECK_PAREN":     ")value(",
		"ENVCHECK_SHELL_OPS": "a;b&c|d<e>f",
		"ENVCHECK_SQUOTE":    "it's",
		"ENVCHECK_DQUOTE":    `say "hi"`,
		"ENVCHECK_BACKSLASH": `C:\new\table`,
		"ENVCHECK_DOLLAR":    "asd$asd ${HOME} $$",
		"ENVCHECK_TEMPLATE":  "{{ .Name }}",
		"ENVCHECK_NEWLINE":   "line1\nline2",
		"ENVCHECK_HASH":      "value #not a comment",
		"ENVCHECK_EQUALS":    "a=b=c",
		"ENVCHECK_SPACES":    "  two  spaces  ",
		"ENVCHECK_UNICODE":   "héllo ✓",
	}
	handWritten := "ENVCHECK_HAND_BASE=base\n" +
		"ENVCHECK_HAND_UNQUOTED=asd$envcheck_unset\n" +
		"ENVCHECK_HAND_DEFAULT=${ENVCHECK_UNSET:-def}\n" +
		`ENVCHECK_HAND_REF="${ENVCHECK_HAND_BASE}-x"` + "\n" +
		"ENVCHECK_HAND_ESCAPED=a$$b\n" +
		"ENVCHECK_HAND_SINGLE='asd$envcheck_unset'\n"
	require.NoError(t, ddevapp.WriteProjectEnvFile(webEnvFile, written, handWritten))

	names := slices.Collect(maps.Keys(written))
	for line := range strings.SplitSeq(strings.TrimSpace(handWritten), "\n") {
		name, _, _ := strings.Cut(line, "=")
		names = append(names, name)
	}
	slices.Sort(names)
	var compose strings.Builder
	compose.WriteString("services:\n  web:\n    environment:\n")
	for _, name := range names {
		fmt.Fprintf(&compose, "      - INTERP_%s=${%s}\n", name, name)
	}
	require.NoError(t, os.WriteFile(composeFile, []byte(compose.String()), 0644))

	require.NoError(t, os.MkdirAll(checkDir, 0755))
	require.NoError(t, fileutil.CopyFile(filepath.Join(origDir, "testdata", t.Name(), "envcheck.php"), filepath.Join(checkDir, "envcheck.php")))
	require.NoError(t, ddevapp.WriteProjectEnvFile(filepath.Join(checkDir, ".env"), written, ""))

	require.NoError(t, app.Restart())
	namesJSON, err := json.Marshal(names)
	require.NoError(t, err)
	envCheck := func(t *testing.T) map[string]map[string]any {
		out, _, err := app.Exec(&ddevapp.ExecOpts{RawCmd: []string{"php", "/var/www/html/.envcheck/envcheck.php", string(namesJSON)}})
		require.NoError(t, err)
		var got map[string]map[string]any
		require.NoError(t, json.Unmarshal([]byte(out), &got), out)
		return got
	}

	// Each source reads the written value unchanged, except these today
	differs := map[string]map[string]string{
		"ENVCHECK_BACKSLASH": {
			"env":          "C:\newtable",
			"interpolated": "C:\new\table",
			"phpdotenv":    "C:\new\table",
			"symfony":      "C:\new\\table",
		},
		// A value that ends in a double quote ends in a backslash
		"ENVCHECK_DQUOTE": {"env": `say "hi\`},
		// The env file is rendered as a Go template when it's written
		"ENVCHECK_TEMPLATE": {"env": "<no value>", "interpolated": "<no value>", "phpdotenv": "<no value>", "symfony": "<no value>"},
	}
	checkWritten := func(t *testing.T, got map[string]map[string]any, sources ...string) {
		for name, value := range written {
			for _, source := range sources {
				want, ok := differs[name][source]
				if !ok {
					want = value
				}
				require.Equal(t, want, got[name][source], "%s from %s", name, source)
			}
		}
	}
	got := envCheck(t)
	checkWritten(t, got, "env", "interpolated")

	// Lines written by hand, as the container gets them and as compose
	// interpolates them
	for name, want := range map[string][2]string{
		"ENVCHECK_HAND_BASE":     {"base", "base"},
		"ENVCHECK_HAND_REF":      {"base-x", "base-x"},
		"ENVCHECK_HAND_SINGLE":   {"asd$envcheck_unset", "asd$envcheck_unset"},
		"ENVCHECK_HAND_UNQUOTED": {"asd$envcheck_unset", "asd"},
		"ENVCHECK_HAND_DEFAULT":  {":-def}", "def"},
		"ENVCHECK_HAND_ESCAPED":  {"a$$b", "a$b"},
	} {
		require.Equal(t, want[0], got[name]["env"], "%s in the container", name)
		require.Equal(t, want[1], got[name]["interpolated"], "%s interpolated", name)
	}

	t.Run("PHP dotenv parsers", func(t *testing.T) {
		// Installing the parsers needs Packagist, so only one CI job runs this
		testcommon.SkipIfGotestShort(t)
		_, _, err := app.Exec(&ddevapp.ExecOpts{Cmd: "composer require --working-dir=/var/www/html/.envcheck -q --no-interaction vlucas/phpdotenv symfony/dotenv"})
		require.NoError(t, err)
		checkWritten(t, envCheck(t), "phpdotenv", "symfony")
	})
}

func TestWriteProjectEnvFile(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	site := TestSites[0]
	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = os.RemoveAll(app.GetConfigPath(".env"))
	})

	testEnvFiles, err := fileutil.ListFilesInDirFullPath(filepath.Join(origDir, "testdata", t.Name()), false)
	require.NoError(t, err)
	appEnvFile := filepath.Join(app.AppRoot, ".env")
	for _, envFileName := range testEnvFiles {
		_ = os.RemoveAll(appEnvFile)
		err = fileutil.CopyFile(envFileName, appEnvFile)
		require.NoError(t, err)
		readEnvMap, readEnvText, err := ddevapp.ReadProjectEnvFile(appEnvFile)
		require.NoError(t, err)
		_ = readEnvMap

		// Override with some new items
		writeEnvMap := map[string]string{
			"DB_VAL_DIDNOTEXIST": "new_db_val_didnotexist",
			"DB_HOST":            "newdbhost",
			"DB_DATABASE":        "newdbdatabase",
			"DB_USERNAME":        "newdbusername",
			"DB_PASSWORD":        "newdbpassword",
			"DB_CONNECTION":      "new_mysql://root:root@somehost/somedb",
		}
		err = ddevapp.WriteProjectEnvFile(appEnvFile, writeEnvMap, readEnvText)
		require.NoError(t, err)

		postWriteEnvMap, postWriteEnvText, err := ddevapp.ReadProjectEnvFile(appEnvFile)
		require.NoError(t, err)

		// Make sure that the values we intended to change got changed
		for k := range writeEnvMap {
			assert.Equal(writeEnvMap[k], postWriteEnvMap[k], "Expected values for %s to match but writeEnvMap[%s]='%s' and postWriteEnvMap[%s]='%s' (envfile=%s)", k, k, writeEnvMap[k], k, postWriteEnvMap[k], envFileName)
		}

		// Now examine all values that should not have been changed
		for k := range readEnvMap {
			if _, ok := writeEnvMap[k]; ok {
				// If we intended to write the var, don't test, as we deliberately overwrite and tested above.
				continue
			}
			assert.Equal(readEnvMap[k], postWriteEnvMap[k], "Expected (unchanged) values for %s to match but readEnvMap[%s]='%s' and postWriteEnvMap[%s]='%s' (envfile=%s)", k, k, readEnvMap[k], k, postWriteEnvMap[k], envFileName)
		}

		// Look for comments that should have been preserved
		origLines := strings.Split(readEnvText, "\n")
		newLines := strings.Split(postWriteEnvText, "\n")
		for i, l := range origLines {
			if strings.HasPrefix(l, `#`) {
				assert.Equal(l, newLines[i], "comment '%s' in original .env expected in revised .env but doesn't match (envfile=%s)", l, envFileName)
			}
		}
	}
}
