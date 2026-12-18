package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseEnvironmentFlag tests how ddev pull and push read --environment.
// Today a comma always starts a new entry and an entry needs exactly one =.
func TestParseEnvironmentFlag(t *testing.T) {
	testCases := []struct {
		env  string
		want map[string]string
		// bad is the entry reported as unparsable
		bad string
	}{
		{env: "", want: map[string]string{}},
		{env: "A=1", want: map[string]string{"A": "1"}},
		{env: "A=1,B=2", want: map[string]string{"A": "1", "B": "2"}},
		{env: "A=1,A=2", want: map[string]string{"A": "2"}},
		{env: "A=", want: map[string]string{"A": ""}},
		{env: "my-var=x", want: map[string]string{"my-var": "x"}},
		{env: " A = 1 ", want: map[string]string{" A ": " 1 "}},
		{env: "URL=https://x?a", want: map[string]string{"URL": "https://x?a"}},
		{env: "TOKEN=abc==", bad: "TOKEN=abc=="},
		{env: "URL=https://x?a=1&b=2", bad: "URL=https://x?a=1&b=2"},
		{env: "LIST=a,b", bad: "b"},
		{env: "HOST_VALUE", bad: "HOST_VALUE"},
		{env: "A=1,", bad: ""},
	}
	for _, tc := range testCases {
		got, err := parseEnvironmentFlag(tc.env)
		if tc.want == nil {
			require.EqualError(t, err, tc.bad, "env=%q", tc.env)
			continue
		}
		require.NoError(t, err, "env=%q", tc.env)
		require.Equal(t, tc.want, got, "env=%q", tc.env)
	}
}

// TestSetWebEnvironment tests the entries --web-environment sets.
// Today a comma always starts a new entry.
func TestSetWebEnvironment(t *testing.T) {
	testCases := []struct {
		value string
		want  []string
	}{
		{"", []string{}},
		{"  ", []string{}},
		{`""`, []string{}},
		{`''`, []string{}},
		{"A=1", []string{"A=1"}},
		{" A=1 ", []string{"A=1"}},
		{"A=1,B=2", []string{"A=1", "B=2"}},
		{"A=1, B=2", []string{"A=1", " B=2"}},
		{"A=1,HOST_VALUE", []string{"A=1", "HOST_VALUE"}},
		{"METHODS=GET,POST", []string{"METHODS=GET", "POST"}},
		{"TOKEN=abc==", []string{"TOKEN=abc=="}},
		{"A=1,", []string{"A=1", ""}},
	}
	for _, tc := range testCases {
		require.Equal(t, tc.want, setWebEnvironment(tc.value), "value=%q", tc.value)
	}
}

// TestAddWebEnvironment tests the entries --web-environment-add adds to the
// existing ones. Today an entry with the same name is kept, see #4959.
func TestAddWebEnvironment(t *testing.T) {
	existing := []string{"SOME_VERSION=2.0", "KEEP=1", "BARE"}
	got := addWebEnvironment(existing, "SOME_VERSION=3.0")
	require.Equal(t, []string{"BARE", "KEEP=1", "SOME_VERSION=2.0", "SOME_VERSION=3.0"}, got)
	got = addWebEnvironment(got, "SOME_VERSION=1.0,NEW=x,KEEP=1")
	require.Equal(t, []string{"BARE", "KEEP=1", "NEW=x", "SOME_VERSION=1.0", "SOME_VERSION=2.0", "SOME_VERSION=3.0"}, got)
	got = addWebEnvironment([]string{"A=1"}, "METHODS=GET,POST")
	require.Equal(t, []string{"A=1", "METHODS=GET", "POST"}, got)
	require.Equal(t, []string{"B=2", "A=1"}, addWebEnvironment([]string{"B=2", "A=1"}, " "))
	require.Nil(t, addWebEnvironment(nil, ""))
}
