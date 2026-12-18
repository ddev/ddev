package ddevapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/stretchr/testify/require"
)

// TestEnvFileTarget tests which service each .env file name applies to
func TestEnvFileTarget(t *testing.T) {
	testCases := []struct {
		baseName string
		target   string
		ok       bool
	}{
		{".env", "", true},
		{".env.local", "", true},
		{".env.web", "web", true},
		{".env.web.local", "web", true},
		{".env.web.myaddon", "web", true},
		{".env.web.myaddon.local", "web", true},
		{".env.redis-build", "redis-build", true},
		// `local` is reserved, so it is never read as a service or a label here
		{".env.local.web", "local", true},
		{".env.example", "", false},
		{".env.web.example", "", false},
		{".envhello", "", false},
		{".env.", "", false},
		{"env.web", "", false},
		{".gitignore", "", false},
	}
	for _, tc := range testCases {
		target, ok := envFileTarget(tc.baseName)
		require.Equal(t, tc.ok, ok, "unexpected ok for %s", tc.baseName)
		require.Equal(t, tc.target, target, "unexpected target for %s", tc.baseName)
	}
}

// TestOrderedEnvFilesInDir tests the order .env files are applied in
func TestOrderedEnvFilesInDir(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		".env.web.myaddon", ".env.local", ".env.web", ".env.busybox.local",
		".env", ".env.busybox", ".env.db.local", ".env.example", ".env.web.example", ".envhello",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("A=b\n"), 0644))
	}
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".env.somedir"), 0755))

	envFiles, err := orderedEnvFilesInDir(dir)
	require.NoError(t, err)
	expected := []string{
		".env", ".env.local",
		".env.busybox", ".env.busybox.local",
		// .env.db.local applies even though there is no .env.db to override
		".env.db.local",
		".env.web", ".env.web.myaddon",
	}
	require.Equal(t, expected, baseNames(envFiles))

	envFiles, err = orderedEnvFilesInDir(filepath.Join(dir, "no-such-dir"))
	require.NoError(t, err)
	require.Empty(t, envFiles)
}

// TestFilterEnvFilesForTarget tests which of the ordered .env files each service gets
func TestFilterEnvFilesForTarget(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".env", ".env.local", ".env.busybox", ".env.db.local", ".env.web", ".env.web.myaddon"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("A=b\n"), 0644))
	}
	envFiles, err := orderedEnvFilesInDir(dir)
	require.NoError(t, err)

	require.Equal(t, []string{".env", ".env.local", ".env.web", ".env.web.myaddon"}, baseNames(filterEnvFilesForTarget(envFiles, "web")))
	require.Equal(t, []string{".env", ".env.local", ".env.db.local"}, baseNames(filterEnvFilesForTarget(envFiles, "db")))
	require.Equal(t, []string{".env", ".env.local"}, baseNames(filterEnvFilesForTarget(envFiles, "no-such-service")))
}

// TestEnvFilesGlobalAndProject tests that global .env files are applied before project ones
func TestEnvFilesGlobalAndProject(t *testing.T) {
	t.Setenv("DDEV_XDG_CONFIG_HOME", t.TempDir())
	globalDir := globalconfig.GetGlobalDdevDir()
	writeEnv := func(dir, name, contents string) {
		require.NoError(t, os.MkdirAll(dir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(contents), 0644))
	}
	writeEnv(globalDir, ".env", "SHARED=global\nGLOBALONLY=yes\n")
	writeEnv(globalDir, ".env.web", "SHARED=globalweb\n")

	app := &DdevApp{Name: t.Name(), AppRoot: t.TempDir()}
	writeEnv(app.AppConfDir(), ".env", "SHARED=project\n")
	writeEnv(app.AppConfDir(), ".env.web.local", "SHARED=projectweblocal\n")

	envFiles, err := app.EnvFiles()
	require.NoError(t, err)
	require.Equal(t, []string{
		filepath.Join(globalDir, ".env"),
		filepath.Join(globalDir, ".env.web"),
		filepath.Join(app.AppConfDir(), ".env"),
		filepath.Join(app.AppConfDir(), ".env.web.local"),
	}, envFiles)

	webEnv, err := app.ReadEnvFilesForTarget("web")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"SHARED": "projectweblocal", "GLOBALONLY": "yes"}, webEnv)

	dbEnv, err := app.ReadEnvFilesForTarget("db")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"SHARED": "project", "GLOBALONLY": "yes"}, dbEnv)
}

// TestGitIgnoreEnvFiles tests that .env.local and .env.*.local stay ignored once they exist
func TestGitIgnoreEnvFiles(t *testing.T) {
	app := &DdevApp{Name: t.Name(), AppRoot: t.TempDir()}
	require.NoError(t, PrepDdevDirectory(app))
	gitIgnore := app.GetConfigPath(".gitignore")
	require.FileExists(t, gitIgnore)

	// A user-owned file drops out of .gitignore, but .env.local must not
	require.NoError(t, os.WriteFile(app.GetConfigPath(".env.local"), []byte("A=b\n"), 0644))
	require.NoError(t, os.WriteFile(app.GetConfigPath(".env.web.local"), []byte("A=b\n"), 0644))
	require.NoError(t, os.MkdirAll(app.GetConfigPath("apache"), 0755))
	require.NoError(t, os.WriteFile(app.GetConfigPath("apache/apache-site.conf"), []byte("# mine\n"), 0644))
	require.NoError(t, PrepDdevDirectory(app))

	contents, err := os.ReadFile(gitIgnore)
	require.NoError(t, err)
	require.Contains(t, string(contents), "\n/.env.local\n")
	require.Contains(t, string(contents), "\n/.env.*.local\n")
	require.NotContains(t, string(contents), "apache/apache-site.conf")

	globalGitIgnore, err := bundledAssets.ReadFile("global_dotddev_assets/.gitignore")
	require.NoError(t, err)
	require.Contains(t, string(globalGitIgnore), "\n/.env.local\n")
	require.Contains(t, string(globalGitIgnore), "\n/.env.*.local\n")
}

func baseNames(paths []string) []string {
	names := make([]string, 0, len(paths))
	for _, p := range paths {
		names = append(names, filepath.Base(p))
	}
	return names
}

// TestReadEnvFileValues tests the value each .ddev/.env line gives containers
// and add-on actions. Several results differ from what compose interpolation
// reads for ${VAR} from the same line.
func TestReadEnvFileValues(t *testing.T) {
	t.Setenv("DDEV_XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("DDEV_TEST_HOST_VALUE", "from-host")
	app := &DdevApp{Name: t.Name(), AppRoot: t.TempDir()}
	require.NoError(t, os.MkdirAll(app.AppConfDir(), 0755))

	testCases := []struct {
		line, name, value string
	}{
		{"PAREN=')value('", "PAREN", ")value("},
		{`SQUOTE="it's"`, "SQUOTE", "it's"},
		{`DQUOTE='say "hi"'`, "DQUOTE", `say "hi"`},
		{`SQ_BACKSLASH='C:\new\table'`, "SQ_BACKSLASH", `C:\new\table`},
		{`UNQUOTED_BACKSLASH=C:\new\table`, "UNQUOTED_BACKSLASH", `C:\new\table`},
		{`UNC_PATH='\\server\share'`, "UNC_PATH", `\\server\share`},
		{`TEMPLATE='{{ .Name }}'`, "TEMPLATE", "{{ .Name }}"},
		{`NEWLINE="line1\nline2"`, "NEWLINE", "line1\nline2"},
		{`CRLF="line1\r\nline2"`, "CRLF", "line1\r\nline2"},
		{"MULTILINE=\"first\nsecond\"", "MULTILINE", "first\nsecond"},
		{"EMPTY=", "EMPTY", ""},
		{"SPACES='  two  spaces  '", "SPACES", "  two  spaces  "},
		{"HASH=value #comment", "HASH", "value"},
		{`DQ_HASH="value #not a comment"`, "DQ_HASH", "value #not a comment"},
		{"export EXPORTED=yes", "EXPORTED", "yes"},
		{"SPACED = spaced value", "SPACED", "spaced value"},
		{"database.default.hostname=db", "database.default.hostname", "db"},
		{"SQ_DOLLAR='$HOME ${HOME}'", "SQ_DOLLAR", "$HOME ${HOME}"},
		{`ESCAPED_DOLLAR="\$dollar"`, "ESCAPED_DOLLAR", "$dollar"},
		// Today these differ from what compose reads from the same line, for
		// backslash escapes, ${VAR:-default}, $$, and values from the host
		{`DQ_BACKSLASH="C:\new\table"`, "DQ_BACKSLASH", "C:\newtable"},
		{`DQ_USERS="C:\Users"`, "DQ_USERS", "C:Users"},
		{`SQ_ESC="a\'b"`, "SQ_ESC", "a'b"},
		{`DEFAULT="${DDEV_TEST_UNSET:-def}"`, "DEFAULT", ":-def}"},
		{`DQ_DOLLAR="a$b"`, "DQ_DOLLAR", "a$b"},
		{"DOUBLE_DOLLAR=pa$$word", "DOUBLE_DOLLAR", "pa$$word"},
		{`DQ_DOUBLE_DOLLAR="pa$$word"`, "DQ_DOUBLE_DOLLAR", "pa$$word"},
		{"HOST_REF=$DDEV_TEST_HOST_VALUE", "HOST_REF", ""},
	}
	for _, tc := range testCases {
		require.NoError(t, os.WriteFile(filepath.Join(app.AppConfDir(), ".env"), []byte(tc.line+"\n"), 0644))
		envMap, err := app.ReadEnvFilesForTarget("web")
		require.NoError(t, err, "line=%q", tc.line)
		require.Equal(t, map[string]string{tc.name: tc.value}, envMap, "line=%q", tc.line)
	}

	// Today these lines stop the start; compose reads all but the second
	for _, line := range []string{`ESCAPES='\n\t\\'`, `TRAILING="ends with \"`, "my-var=x", "BARE_NAME"} {
		require.NoError(t, os.WriteFile(filepath.Join(app.AppConfDir(), ".env"), []byte(line+"\n"), 0644))
		_, err := app.ReadEnvFilesForTarget("web")
		require.Error(t, err, "line=%q", line)
	}
}

// TestWriteProjectEnvFileValues tests how ddev dotenv set and the project
// types write a value to a .env file and read it back
func TestWriteProjectEnvFileValues(t *testing.T) {
	testCases := []struct {
		value string
		// written is the line in the file, read is the value read back
		written, read string
		// again is the file after the same value is written a second time,
		// when it differs from written
		again string
	}{
		{value: "db", written: `V="db"`, read: "db"},
		{value: "", written: `V=""`, read: ""},
		{value: "  two  spaces  ", written: `V="  two  spaces  "`, read: "  two  spaces  "},
		{value: "it's", written: `V="it's"`, read: "it's"},
		{value: `"t'h"i's`, written: `V="\"t'h\"i's"`, read: `"t'h"i's`},
		{value: "a;b&c|d<e>f", written: `V="a;b&c|d<e>f"`, read: "a;b&c|d<e>f"},
		{value: "a)b;c`id`", written: "V=\"a)b;c`id`\"", read: "a)b;c`id`"},
		{value: "$HOME ${HOME}", written: `V="\$HOME \${HOME}"`, read: "$HOME ${HOME}"},
		{value: "value #not a comment", written: `V="value #not a comment"`, read: "value #not a comment"},
		{value: "a=b=c", written: `V="a=b=c"`, read: "a=b=c"},
		{value: "héllo ✓", written: `V="héllo ✓"`, read: "héllo ✓"},
		// Today a value that ends in a double quote reads back with a
		// backslash in its place
		{value: `say "hi"`, written: `V="say \"hi\""`, read: `say "hi\`},
		// Today backslashes aren't escaped, so \n reads back as a newline
		// and \t loses its backslash
		{value: `C:\new\table`, written: `V="C:\new\table"`, read: "C:\newtable"},
		// Today the file is rendered as a Go template when it's written
		{value: "{{ .Name }}", written: `V="<no value>"`, read: "<no value>"},
		// Today writing a multi-line value again replaces only its first line
		{value: "line1\nline2", written: "V=\"line1\nline2\"", read: "line1\nline2", again: "V=\"line1\nline2\"\nline2\""},
		{value: "line1\r\nline2", written: "V=\"line1\r\nline2\"", read: "line1\nline2", again: "V=\"line1\r\nline2\"\nline2\""},
	}
	for _, tc := range testCases {
		envFile := filepath.Join(t.TempDir(), ".env")
		require.NoError(t, WriteProjectEnvFile(envFile, map[string]string{"V": tc.value}, ""))
		contents, err := os.ReadFile(envFile)
		require.NoError(t, err)
		require.Equal(t, tc.written+"\n", string(contents), "value=%q", tc.value)
		envMap, envText, err := ReadProjectEnvFile(envFile)
		require.NoError(t, err, "value=%q", tc.value)
		require.Equal(t, tc.read, envMap["V"], "value=%q", tc.value)

		require.NoError(t, WriteProjectEnvFile(envFile, map[string]string{"V": tc.value}, envText))
		contents, err = os.ReadFile(envFile)
		require.NoError(t, err)
		if tc.again == "" {
			tc.again = tc.written
		}
		require.Equal(t, tc.again+"\n", string(contents), "value=%q written twice", tc.value)
	}

	// Today a value ending in a backslash is written, but can't be read back
	envFile := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, WriteProjectEnvFile(envFile, map[string]string{"V": `ends with \`}, ""))
	_, _, err := ReadProjectEnvFile(envFile)
	require.ErrorContains(t, err, "unterminated quoted value")
}

// TestWriteProjectEnvFileExistingLines tests how a value is written into a
// .env file that already has other lines
func TestWriteProjectEnvFileExistingLines(t *testing.T) {
	testCases := []struct {
		name, seed, want string
	}{
		{
			name: "replaces the value in place",
			seed: "A=1\nDB_HOST=x\nB=2\n",
			want: "A=1\nDB_HOST=\"db\"\nB=2\n",
		},
		{
			name: "appends a missing key",
			seed: "A=1",
			want: "A=1\nDB_HOST=\"db\"\n",
		},
		{
			name: "keeps $ in other lines",
			seed: "HELLO=asd$HOME\nREF=\"${HELLO}-x\"\n",
			want: "HELLO=asd$HOME\nREF=\"${HELLO}-x\"\nDB_HOST=\"db\"\n",
		},
		{
			// Today the written line loses its CR
			name: "CRLF",
			seed: "A=1\r\nDB_HOST=x\r\nB=2\r\n",
			want: "A=1\r\nDB_HOST=\"db\"\nB=2\r\n",
		},
		{
			// Today the export line isn't matched, so the key is added again
			name: "export prefix",
			seed: "export DB_HOST=x\n",
			want: "export DB_HOST=x\nDB_HOST=\"db\"\n",
		},
		{
			// Today every commented line for the key is uncommented
			name: "two commented lines",
			seed: "# DB_HOST=127.0.0.1\n#DB_HOST=second\n",
			want: "DB_HOST=\"db\"\nDB_HOST=\"db\"\n",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			envFile := filepath.Join(t.TempDir(), ".env")
			require.NoError(t, os.WriteFile(envFile, []byte(tc.seed), 0644))
			_, envText, err := ReadProjectEnvFile(envFile)
			require.NoError(t, err)
			require.NoError(t, WriteProjectEnvFile(envFile, map[string]string{"DB_HOST": "db"}, envText))
			contents, err := os.ReadFile(envFile)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(contents))
		})
	}

	// Today the whole file is rendered as a Go template, so {{ in another
	// line stops the write
	envFile := filepath.Join(t.TempDir(), ".env")
	seed := "APP_NAME=\"{{ not a template }}\"\n"
	require.NoError(t, os.WriteFile(envFile, []byte(seed), 0644))
	err := WriteProjectEnvFile(envFile, map[string]string{"DB_HOST": "db"}, seed)
	require.ErrorContains(t, err, `function "a" not defined`)
}

// TestWriteProjectEnvFileUnchanged tests that a project-type .env update
// rewrites the file every time, even when no value changes
func TestWriteProjectEnvFileUnchanged(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), ".env")
	values := map[string]string{"DB_HOST": "db"}

	require.NoError(t, WriteProjectEnvFile(envFile, values, "DB_HOST=\"db\"\n"))
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	require.NoError(t, os.Chtimes(envFile, past, past))
	require.NoError(t, WriteProjectEnvFile(envFile, values, "DB_HOST=\"db\"\n"))
	info, err := os.Stat(envFile)
	require.NoError(t, err)
	require.False(t, info.ModTime().Equal(past), "today an unchanged .env is rewritten")

	require.NoError(t, WriteProjectEnvFile(envFile, map[string]string{"DB_HOST": "db2"}, "DB_HOST=\"db\"\n"))
	contents, err := os.ReadFile(envFile)
	require.NoError(t, err)
	require.Equal(t, "DB_HOST=\"db2\"\n", string(contents))
}
