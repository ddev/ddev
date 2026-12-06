package ddevapp

import (
	"os"
	"testing"

	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/stretchr/testify/require"
)

// TestRouterComposeFullMode checks that .router-compose-full.yaml, which can
// contain secrets from router-compose.*.yaml, is readable only by its owner,
// including when an older version left it world-readable.
func TestRouterComposeFullMode(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("Windows doesn't use Unix file modes")
	}
	fullPath := FullRenderedRouterComposeYAMLPath()
	if _, err := os.Stat(fullPath); err == nil {
		require.NoError(t, os.Chmod(fullPath, 0644))
	}

	path, err := generateRouterCompose(nil)
	require.NoError(t, err)
	require.Equal(t, fullPath, path)

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}
