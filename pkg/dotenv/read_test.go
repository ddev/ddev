package dotenv_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ddev/ddev/pkg/dotenv"
	"github.com/stretchr/testify/require"
)

func writeEnvFile(t *testing.T, contents string) string {
	path := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0644))
	return path
}

// TestRead tests the order of files and where $NAME and a bare NAME come from
func TestRead(t *testing.T) {
	t.Setenv("DOTENV_TEST_HOST", "from-host")
	first := writeEnvFile(t, "A=first\nB=first\nDOTENV_TEST_HOST=from-file\n")
	second := writeEnvFile(t, "\ufeffA=second\r\nREF=${B}-x\r\nHOST_REF=$DOTENV_TEST_HOST\r\nDOTENV_TEST_HOST\r\nDOTENV_TEST_UNSET\r\n")

	got, err := dotenv.Read(first, second)
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"A": "second", "B": "first", "REF": "first-x",
		"HOST_REF": "from-host", "DOTENV_TEST_HOST": "from-host",
	}, got)

	got, err = dotenv.Read()
	require.NoError(t, err)
	require.Empty(t, got)

	broken := writeEnvFile(t, "A=\"unterminated\n")
	_, err = dotenv.Read(broken)
	require.ErrorContains(t, err, broken)
}

// TestReadNames tests that names don't depend on what the host sets
func TestReadNames(t *testing.T) {
	names, err := dotenv.ReadNames(
		writeEnvFile(t, "A=1\nREQUIRED=${DOTENV_TEST_UNSET:?must be set}\n"),
		writeEnvFile(t, "B=$DOTENV_TEST_UNSET\nDOTENV_TEST_UNSET"),
	)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"A": true, "B": true, "REQUIRED": true, "DOTENV_TEST_UNSET": true}, names)
}

// TestReadApp tests that only ${NAME} from an earlier line expands
func TestReadApp(t *testing.T) {
	t.Setenv("DOTENV_TEST_HOST", "from-host")
	got, err := dotenv.ReadApp(writeEnvFile(t, "\ufeff"+`UNQUOTED=a$DOTENV_TEST_HOST
DOUBLE="a$DOTENV_TEST_HOST"
SINGLE='a$DOTENV_TEST_HOST'
BRACED=${DOTENV_TEST_HOST:-default}
UNCLOSED=${bad
ESCAPED="a\$b"
ESCAPED_BACKSLASH="a\\$b"
DOUBLED=$$
ESCAPES="say \"hi\"\tthere"
COMMENT=a$b # $not part of the value
SPACED = $x
COLON: $y
export EXPORTED=$z
EMPTY= # $x
EQUALS=='$x'
É=$x
MULTI="line1
$DOTENV_TEST_HOST line2"
# COMMENTED=$q
`))
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"UNQUOTED":          "a$DOTENV_TEST_HOST",
		"DOUBLE":            "a$DOTENV_TEST_HOST",
		"SINGLE":            "a$DOTENV_TEST_HOST",
		"BRACED":            "${DOTENV_TEST_HOST:-default}",
		"UNCLOSED":          "${bad",
		"ESCAPED":           "a$b",
		"ESCAPED_BACKSLASH": `a\$b`,
		"DOUBLED":           "$$",
		"ESCAPES":           "say \"hi\"\tthere",
		"COMMENT":           "a$b",
		"SPACED":            "$x",
		"COLON":             "$y",
		"EXPORTED":          "$z",
		"EMPTY":             "# $x",
		"EQUALS":            "='$x'",
		"É":                 "$x",
		"MULTI":             "line1\n$DOTENV_TEST_HOST line2",
	}, got)

	got, err = dotenv.ReadApp(writeEnvFile(t, `APP_NAME=Shop
DOUBLE="${APP_NAME}"
UNQUOTED=${APP_NAME}-x
SINGLE='${APP_NAME}'
ESCAPED="\${APP_NAME}"
NO_BRACES="$APP_NAME"
AFTER_DOLLAR="$${APP_NAME}"
FROM_LATER=${LATER}
FROM_HOST=${DOTENV_TEST_HOST}
LATER=1
`))
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"APP_NAME":     "Shop",
		"DOUBLE":       "Shop",
		"UNQUOTED":     "Shop-x",
		"SINGLE":       "${APP_NAME}",
		"ESCAPED":      "${APP_NAME}",
		"NO_BRACES":    "$APP_NAME",
		"AFTER_DOLLAR": "$Shop",
		"FROM_LATER":   "${LATER}",
		"FROM_HOST":    "${DOTENV_TEST_HOST}",
		"LATER":        "1",
	}, got)
}
