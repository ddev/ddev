package dotenv_test

import (
	"math/rand"
	"strings"
	"testing"

	composedotenv "github.com/compose-spec/compose-go/v2/dotenv"
	"github.com/ddev/ddev/pkg/dotenv"
	"github.com/joho/godotenv"
	"github.com/stretchr/testify/require"
)

// TestUpdate tests that only the named variables change
func TestUpdate(t *testing.T) {
	testCases := []struct {
		name, text string
		values     map[string]string
		want       string
	}{
		{"empty file", "", map[string]string{"B": "2", "A": "1"}, "A=\"1\"\nB=\"2\"\n"},
		{"no values", "A=1\r\n# comment", nil, "A=1\r\n# comment"},
		{"no trailing newline", "X=1", map[string]string{"A": "a"}, "X=1\nA=\"a\"\n"},
		{"similar names", "KEY_LONG=1\nKEY=old\nMY_KEY=x\n", map[string]string{"KEY": "new"}, "KEY_LONG=1\nKEY=\"new\"\nMY_KEY=x\n"},
		{"dotted name", "a.b = old\naxb = keep\n", map[string]string{"a.b": "new"}, "a.b=\"new\"\naxb = keep\n"},
		{"empty old value", "KEY=\nNEXT=1\n", map[string]string{"KEY": "new"}, "KEY=\"new\"\nNEXT=1\n"},
		{"indented", "  KEY=\told\n", map[string]string{"KEY": "new"}, "  KEY=\"new\"\n"},
		{"spaces around =", "A= \nB = old\nexport C= old # note\nD= \r\n", map[string]string{"A": "1", "B": "2", "C": "3", "D": "4"}, "A=\"1\" \nB=\"2\"\nexport C=\"3\" # note\nD=\"4\" \r\n"},
		{"comment after an empty value", "A= # one\nB = # two\nC: # three\n", map[string]string{"A": "1", "B": "2", "C": "3"}, "A=\"1\" # one\nB=\"2\" # two\nC=\"3\" # three\n"},
		{"trailing comments", "A=old # one\nB=\"old\" # two\nC=a#b\n", map[string]string{"A": "1", "B": "2", "C": "3"}, "A=\"1\" # one\nB=\"2\" # two\nC=\"3\"\n"},
		{"several spaces and tabs", "A \t = \t old \t # one\nB= \t # two\nC=\"old\"\t\t# three\n", map[string]string{"A": "1", "B": "2", "C": "3"}, "A=\"1\" \t # one\nB=\"2\" \t # two\nC=\"3\"\t\t# three\n"},
		{"multi-line value", "KEY=\"line1\nline2\"\nNEXT=1\n", map[string]string{"KEY": "new"}, "KEY=\"new\"\nNEXT=1\n"},
		{"lines inside a multi-line value", "TEXT=\"first\nKEY=inside\n# OTHER=inside\"\nKEY=old\n", map[string]string{"KEY": "new", "OTHER": "o"}, "TEXT=\"first\nKEY=inside\n# OTHER=inside\"\nKEY=\"new\"\nOTHER=\"o\"\n"},
		{"escaped quote", `KEY="a \" b"` + "\nNEXT=1\n", map[string]string{"KEY": "new"}, "KEY=\"new\"\nNEXT=1\n"},
		{"backslash before a closing single quote", `DIR='C:\dir\'` + "\nKEY=old\nNAME='x'\n", map[string]string{"DIR": "d", "KEY": "new"}, "DIR=\"d\"\nKEY=\"new\"\nNAME='x'\n"},
		{"text after the closing quote", `KEY="a"'b' # c` + "\nNEXT=1\n", map[string]string{"KEY": "new"}, "KEY=\"new\" # c\nNEXT=1\n"},
		{"unterminated quote", "KEY=\"old\nNEXT=1\n", map[string]string{"KEY": "new"}, "KEY=\"new\"\nNEXT=1\n"},
		{"active line wins over a commented one", "# KEY=example\nKEY=old\n", map[string]string{"KEY": "new"}, "# KEY=example\nKEY=\"new\"\n"},
		{"duplicate lines", "KEY=1\nKEY=2\n", map[string]string{"KEY": "3"}, "KEY=\"3\"\nKEY=\"3\"\n"},
		{"only the first commented line", "# KEY=a\n#KEY=b\n", map[string]string{"KEY": "new"}, "KEY=\"new\"\n#KEY=b\n"},
		{"prose comment", "# KEY: describes the key\n", map[string]string{"KEY": "new"}, "# KEY: describes the key\nKEY=\"new\"\n"},
		{"colon separator", "KEY: old\n", map[string]string{"KEY": "new"}, "KEY=\"new\"\n"},
		{"export", "export A=old\n# export B=old\n", map[string]string{"A": "1", "B": "2", "C": "3"}, "export A=\"1\"\nexport B=\"2\"\nexport C=\"3\"\n"},
		{"CRLF", "A=old\r\n# B=old\r\nX=1\r\n", map[string]string{"A": "1", "B": "2", "C": "3"}, "A=\"1\"\r\nB=\"2\"\r\nX=1\r\nC=\"3\"\r\n"},
		{"BOM", "\ufeffKEY=old\n", map[string]string{"KEY": "new"}, "\ufeffKEY=\"new\"\n"},
		{"template and $", "X={{ a }}$Y\n", map[string]string{"KEY": "{{ .Z }} $1 $$"}, "X={{ a }}$Y\nKEY=\"{{ .Z }} \\$1 \\$\\$\"\n"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := dotenv.Update(tc.text, tc.values)
			require.Equal(t, tc.want, got)
			require.Equal(t, got, dotenv.Update(got, tc.values), "a second update must change nothing")
		})
	}
}

// TestQuoteReadsBack tests random values with the parsers for containers
// (godotenv) and for ${VAR} in compose files (compose-go)
func TestQuoteReadsBack(t *testing.T) {
	chars := []string{"a", "n", "t", " ", `\`, `"`, "'", "$", "{", "}", "#", "\n", "\r", "=", "(", "`", "é"}
	random := rand.New(rand.NewSource(1))
	for range 20000 {
		var b strings.Builder
		for range random.Intn(8) {
			b.WriteString(chars[random.Intn(len(chars))])
		}
		value := b.String()
		text := dotenv.Update("BEFORE=1\nAFTER=2\n", map[string]string{"V": value})
		text = dotenv.Update(text, map[string]string{"V": value, "LAST": "3"})
		want := map[string]string{"BEFORE": "1", "AFTER": "2", "V": value, "LAST": "3"}

		got, err := composedotenv.UnmarshalWithLookup(text, nil)
		require.NoError(t, err, "value=%q", value)
		require.Equal(t, want, got)

		// godotenv can't read these back however they are written
		if strings.HasSuffix(value, `\`) || strings.HasSuffix(value, `"`) && strings.ContainsAny(value, "'\r\n") {
			continue
		}
		got, err = godotenv.Unmarshal(text)
		require.NoError(t, err, "value=%q", value)
		require.Equal(t, want, got)
	}
}
