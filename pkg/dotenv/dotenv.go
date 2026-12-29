// Package dotenv reads .env files and edits their text.
package dotenv

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	composedotenv "github.com/compose-spec/compose-go/v2/dotenv"
)

var (
	// Compose also accepts NAME: value, and any letter in a name
	assignmentRegex = regexp.MustCompile(`^[ \t]*(export[ \t]+)?([\p{L}\p{N}_.\-\[\]]+)[ \t]*[=:][ \t]*`)
	// Only = here, so prose like "# Note: ..." is not an assignment
	commentedRegex = regexp.MustCompile(`^[ \t]*#+[ \t]*(export[ \t]+)?([\p{L}\p{N}_.\-\[\]]+)[ \t]*=`)
	commentRegex   = regexp.MustCompile(`[ \t]#`)
	// Values that need no other quotes for compose, phpdotenv, Symfony or bash
	portableRegex = regexp.MustCompile(`^("[^"$\\]*"|'[^'$\\\n]*'|[^\s"'#$\\;&|<>()~\x60]*)$`)
)

var quoteReplacer = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\r", `\r`)

// Quote returns value quoted for a .env file, so that it is read back
// unchanged, with no expansion.
//
// Double quotes are the default. Parsers disagree on `\\` inside them, so a value
// with a backslash is single-quoted if it can be.
func Quote(value string) string {
	if strings.Contains(value, `\`) &&
		!strings.ContainsAny(value, "'\r\n") && !strings.HasSuffix(value, `\`) {
		return "'" + value + "'"
	}
	return `"` + quoteReplacer.Replace(value) + `"`
}

// assignment is where one NAME=value sits in the text.
type assignment struct {
	name      string
	export    bool
	commented bool
	lineStart int
	nameEnd   int
	// The value includes its quotes, but not a trailing comment or line ending
	valueStart int
	valueEnd   int
}

// Update returns text with each name in values set to its quoted value.
//
// An assignment that already has the value is left as written. Others keep
// their place, `export` prefix and trailing comment, but not spaces around =,
// which Symfony and bash can't read.
// Without one, the first commented-out assignment is uncommented, and
// otherwise the variable is appended, sorted by name.
func Update(text string, values map[string]string) string {
	type edit struct {
		start, end  int
		replacement string
	}
	assignments := findAssignments(text)
	appendPrefix := ""
	if slices.ContainsFunc(assignments, func(a assignment) bool { return a.export && !a.commented }) {
		appendPrefix = "export "
	}

	var edits []edit
	var appended []string
	for _, name := range slices.Sorted(maps.Keys(values)) {
		quoted := Quote(values[name])
		found := false
		for _, a := range assignments {
			if a.name == name && !a.commented {
				if !hasValue(text, a, values[name]) {
					edits = append(edits, edit{a.nameEnd, a.valueEnd, "=" + quoted})
				}
				found = true
			}
		}
		if found {
			continue
		}
		i := slices.IndexFunc(assignments, func(a assignment) bool { return a.name == name })
		if i < 0 {
			appended = append(appended, appendPrefix+name+"="+quoted)
			continue
		}
		prefix := ""
		if assignments[i].export {
			prefix = "export "
		}
		edits = append(edits, edit{assignments[i].lineStart, assignments[i].valueEnd, prefix + name + "=" + quoted})
	}

	// From the end, so earlier offsets stay valid
	slices.SortFunc(edits, func(a, b edit) int { return b.start - a.start })
	for _, e := range edits {
		text = text[:e.start] + e.replacement + text[e.end:]
	}

	if len(appended) > 0 {
		newline := "\n"
		if strings.Contains(text, "\r\n") {
			newline = "\r\n"
		}
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += newline
		}
		text += strings.Join(appended, newline) + newline
	}
	return text
}

// hasValue reports whether every parser reads value from a.
func hasValue(text string, a assignment, value string) bool {
	raw := text[a.valueStart:a.valueEnd]
	if text[a.nameEnd:a.valueStart] != "=" || !portableRegex.MatchString(raw) {
		return false
	}
	// Up to the line's end: compose reads the comment in `NAME= # comment` as the value
	rest := text[a.valueStart:lineEnd(text, a.valueEnd)]
	parsed, err := composedotenv.UnmarshalWithLookup("V="+rest, nil)
	return err == nil && parsed["V"] == value && strings.Contains(raw, value)
}

// findAssignments locates every assignment in text, commented-out ones included.
func findAssignments(text string) []assignment {
	var found []assignment
	pos := 0
	if strings.HasPrefix(text, "\ufeff") {
		pos = len("\ufeff")
	}
	for pos < len(text) {
		end := lineEnd(text, pos)
		line := strings.TrimSuffix(text[pos:end], "\r")
		if m := assignmentRegex.FindStringSubmatchIndex(line); m != nil {
			a := assignment{name: line[m[4]:m[5]], export: m[2] >= 0, lineStart: pos, nameEnd: pos + m[5]}
			a.valueEnd = valueEnd(text, pos+m[1])
			a.valueStart = min(pos+m[1], a.valueEnd)
			end = lineEnd(text, a.valueEnd)
			found = append(found, a)
		} else if m := commentedRegex.FindStringSubmatchIndex(line); m != nil {
			found = append(found, assignment{name: line[m[4]:m[5]], export: m[2] >= 0, commented: true, lineStart: pos, valueEnd: pos + len(line)})
		}
		pos = end + 1
	}
	return found
}

// valueEnd returns where the value starting at start ends. A quoted value can
// span several lines.
func valueEnd(text string, start int) int {
	from := start
	if start < len(text) && (text[start] == '"' || text[start] == '\'') {
		if closing := closingQuote(text, start); closing >= 0 {
			if endsValue(text, closing+1) {
				return closing + 1
			}
			// More text follows the quote, such as in "a"b. On a later line, it is
			// another value's quote, and this one is unterminated.
			if closing < lineEnd(text, start) {
				from = closing + 1
			}
		}
	}
	end := lineEnd(text, from)
	// The space can be right before start, as in NAME= # comment
	if i := commentRegex.FindStringIndex(text[from-1 : end]); i != nil {
		end = from - 1 + i[0]
	}
	return len(strings.TrimRight(text[:end], " \t\r"))
}

// closingQuote returns the index of the quote closing the one at start, or -1.
func closingQuote(text string, start int) int {
	for i := start + 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			// PHP parsers read \ literally in single quotes, as in 'C:\dir\'
			if text[start] == '\'' && strings.HasPrefix(text[i+1:], "'") && endsValue(text, i+2) {
				return i + 1
			}
			i++
		case text[start]:
			return i
		}
	}
	return -1
}

// endsValue reports whether only a comment, if anything, follows pos on its line.
func endsValue(text string, pos int) bool {
	rest := strings.TrimSpace(text[pos:lineEnd(text, pos)])
	return rest == "" || strings.HasPrefix(rest, "#")
}

// lineEnd returns the index of the next newline at or after pos, or len(text).
func lineEnd(text string, pos int) int {
	if i := strings.IndexByte(text[pos:], '\n'); i >= 0 {
		return pos + i
	}
	return len(text)
}
