package ddevapp

import (
	"os/exec"
	"testing"

	"github.com/ddev/ddev/pkg/util"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestProviderInfoField tests that the InfoCommand field exists in ProviderInfo
func TestProviderInfoField(t *testing.T) {
	assert := asrt.New(t)

	// Test that InfoCommand field is properly defined in ProviderInfo
	p := Provider{
		InfoCommand: ProviderCommand{
			Command: "echo test",
			Service: "web",
		},
	}

	assert.Equal("echo test", p.InfoCommand.Command)
	assert.Equal("web", p.InfoCommand.Service)
}

// TestProviderInjectedEnvironment tests what a provider command gets for each
// environment_variables value. Today only spaces are escaped, see #3499.
func TestProviderInjectedEnvironment(t *testing.T) {
	require.Equal(t, "true", (&Provider{}).injectedEnvironment())

	home, err := exec.Command(util.FindBashPath(), "-c", `printf '%s' "$HOME"`).Output()
	require.NoError(t, err)
	testCases := []struct {
		value, want string
		// fails is true when the value breaks the command
		fails bool
	}{
		{value: "plain", want: "plain"},
		{value: "two words", want: "two words"},
		{value: "${DDEV_TEST_PROVIDER_VAR}-main", want: "site-main"},
		{value: "~/tmp/repo", want: string(home) + "/tmp/repo"},
		{value: `say "hi"`, want: "say hi"},
		{value: `C:\Users\me`, want: "C:Usersme"},
		// The escaped space makes "echo x" one command name, which isn't found
		{value: "$(echo x)", want: ""},
		{value: "a`echo y`b", want: "ab"},
		{value: "abc) def", fails: true},
		{value: "it's", fails: true},
		{value: `p@ss"word`, fails: true},
	}
	for _, tc := range testCases {
		p := &Provider{EnvironmentVariables: map[string]string{"value": tc.value}}
		script := "DDEV_TEST_PROVIDER_VAR=site; " + p.injectedEnvironment() + `; printf '%s' "$value"`
		out, err := exec.Command(util.FindBashPath(), "-c", script).Output()
		if tc.fails {
			require.Error(t, err, "value=%q out=%q", tc.value, out)
			continue
		}
		require.NoError(t, err, "value=%q", tc.value)
		require.Equal(t, tc.want, string(out), "value=%q", tc.value)
	}
}
