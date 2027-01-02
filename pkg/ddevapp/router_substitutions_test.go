package ddevapp

import (
	"net"
	"testing"

	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

// TestParseFormatRouterPortSubstitutions checks the round-trip and
// malformed-input behavior of the RouterPortSubstitutionsLabel serialization.
func TestParseFormatRouterPortSubstitutions(t *testing.T) {
	require.Equal(t, map[string]string{}, parseRouterPortSubstitutions(""))
	require.Equal(t, map[string]string{"80": "30000"}, parseRouterPortSubstitutions("80=30000"))
	require.Equal(t, map[string]string{"80": "30000", "443": "30001"}, parseRouterPortSubstitutions("80=30000,443=30001"))
	// Malformed pairs are skipped rather than breaking the whole label
	require.Equal(t, map[string]string{"80": "30000"}, parseRouterPortSubstitutions("80=30000,junk,=1,2="))

	require.Equal(t, "", formatRouterPortSubstitutions(map[string]string{}))
	// Output is sorted for determinism
	require.Equal(t, "443=30001,80=30000", formatRouterPortSubstitutions(map[string]string{"80": "30000", "443": "30001"}))

	roundTrip := parseRouterPortSubstitutions(formatRouterPortSubstitutions(map[string]string{"80": "30000", "443": "30001", "8025": "30002"}))
	require.Equal(t, map[string]string{"80": "30000", "443": "30001", "8025": "30002"}, roundTrip)
}

// TestKnownRouterPortSubstitutions checks that the router label and the
// in-process map are merged, with the in-process map winning on conflict.
func TestKnownRouterPortSubstitutions(t *testing.T) {
	origSubstitutions := RouterPortSubstitutions
	t.Cleanup(func() {
		RouterPortSubstitutions = origSubstitutions
	})

	router := &container.Summary{
		Labels: map[string]string{
			RouterPortSubstitutionsLabel: "80=30000,443=30001",
		},
	}

	RouterPortSubstitutions = map[string]string{}
	require.Equal(t, map[string]string{"80": "30000", "443": "30001"}, knownRouterPortSubstitutions(router))

	// nil router yields only the in-process entries
	RouterPortSubstitutions = map[string]string{"8025": "30002"}
	require.Equal(t, map[string]string{"8025": "30002"}, knownRouterPortSubstitutions(nil))

	// In-process entries overlay the label and win on conflict
	RouterPortSubstitutions = map[string]string{"80": "30005", "8025": "30002"}
	require.Equal(t, map[string]string{"80": "30005", "443": "30001", "8025": "30002"}, knownRouterPortSubstitutions(router))

	// Router without the label contributes nothing
	RouterPortSubstitutions = map[string]string{}
	require.Equal(t, map[string]string{}, knownRouterPortSubstitutions(&container.Summary{Labels: map[string]string{}}))
}

// TestAssignTraefikMonitorPort checks when the Traefik monitor gets a substitute.
func TestAssignTraefikMonitorPort(t *testing.T) {
	origPort, origSubstitutions, origAssigned := globalconfig.DdevGlobalConfig.TraefikMonitorPort, RouterPortSubstitutions, RouterSubstitutePortsAssigned
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = listener.Close()
		globalconfig.DdevGlobalConfig.TraefikMonitorPort, RouterPortSubstitutions, RouterSubstitutePortsAssigned = origPort, origSubstitutions, origAssigned
	})
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	globalconfig.DdevGlobalConfig.TraefikMonitorPort = port
	RouterPortSubstitutions, RouterSubstitutePortsAssigned = map[string]string{}, map[int]bool{}

	// The router itself holds the port
	require.Equal(t, port, assignTraefikMonitorPort(&container.Summary{}, []string{port}, nil))
	require.Empty(t, RouterPortSubstitutions)

	// Another process holds it, so the first port that no project uses is taken
	first := assignTraefikMonitorPort(nil, nil, nil)
	require.NotEqual(t, port, first)
	require.Equal(t, map[string]string{port: first}, RouterPortSubstitutions)
	RouterPortSubstitutions, RouterSubstitutePortsAssigned = map[string]string{}, map[int]bool{}
	second := assignTraefikMonitorPort(nil, nil, []string{first})
	require.NotContains(t, []string{port, first}, second)

	// The running router keeps its substitute, known from its label
	RouterPortSubstitutions = map[string]string{}
	router := &container.Summary{Labels: map[string]string{RouterPortSubstitutionsLabel: port + "=" + second}}
	require.Equal(t, second, assignTraefikMonitorPort(router, []string{second}, nil))

	// Once the port is free, a new router gets it back
	require.NoError(t, listener.Close())
	RouterPortSubstitutions = map[string]string{port: second}
	require.Equal(t, port, assignTraefikMonitorPort(nil, nil, nil))
	require.Empty(t, RouterPortSubstitutions)
}
