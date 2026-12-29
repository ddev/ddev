package dotenv

import (
	"os"
	"regexp"
	"strings"

	composedotenv "github.com/compose-spec/compose-go/v2/dotenv"
	composetypes "github.com/compose-spec/compose-go/v2/types"
)

// Read merges env files the way compose does for ${VAR} in compose files, so
// $NAME and a bare NAME line take their value from the host first.
func Read(paths ...string) (map[string]string, error) {
	return composedotenv.GetEnvFromFile(composetypes.NewMapping(os.Environ()), paths)
}

// ReadNames returns the names that env files set, bare NAME lines included.
func ReadNames(paths ...string) (map[string]bool, error) {
	names := map[string]bool{}
	for _, path := range paths {
		// Every lookup succeeds, so an unset variable can't warn or fail
		values, err := composedotenv.ReadFile(path, func(string) (string, bool) { return "x", true })
		if err != nil {
			return nil, err
		}
		for name := range values {
			names[name] = true
		}
	}
	return names, nil
}

// ReadApp reads an application's own .env. ${NAME} expands if an earlier line
// sets it, and any other $ stays, since frameworks disagree on what it means.
func ReadApp(path string) (map[string]string, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseApp(string(contents))
}

var (
	dollarRegex       = regexp.MustCompile(`\$(\{\w+\})?`)
	quotedDollarRegex = regexp.MustCompile(`(?s)\\.|\$(\{\w+\})?`)
)

// parseApp doubles each $ that has to stay, which is how compose escapes it.
func parseApp(text string) (map[string]string, error) {
	var b strings.Builder
	pos := 0
	seen := map[string]bool{}
	escape := func(match string) string {
		if match[0] == '\\' || seen[strings.Trim(match, "${}")] {
			return match
		}
		return "$" + match
	}
	for _, a := range findAssignments(text) {
		if a.commented {
			continue
		}
		// Comments too: compose reads the one in `NAME= # comment` as the value
		b.WriteString(dollarRegex.ReplaceAllStringFunc(text[pos:a.valueStart], escape))
		value := text[a.valueStart:a.valueEnd]
		switch {
		case strings.HasPrefix(value, "'"):
			b.WriteString(value)
		case strings.HasPrefix(value, `"`):
			b.WriteString(quotedDollarRegex.ReplaceAllStringFunc(value, escape))
		default:
			b.WriteString(dollarRegex.ReplaceAllStringFunc(value, escape))
		}
		pos = a.valueEnd
		seen[a.name] = true
	}
	b.WriteString(dollarRegex.ReplaceAllStringFunc(text[pos:], escape))
	return composedotenv.UnmarshalWithLookup(strings.TrimPrefix(b.String(), "\ufeff"), nil)
}
