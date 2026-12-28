package ddevapp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDetermineStatus checks the project status for combinations of web and db statuses.
func TestDetermineStatus(t *testing.T) {
	for _, tc := range []struct{ web, db, expected string }{
		{SiteRunning, SiteRunning, SiteRunning},
		{SiteStarting, SiteStarting, SiteStarting},
		{SiteStarting, SiteRunning, SiteStarting},
		{SiteRunning, SiteStarting, SiteStarting},
		{SiteRunning, SiteStopped, SiteUnhealthy},
		{SiteRunning, SitePaused, SiteUnhealthy},
	} {
		t.Run("web "+tc.web+", db "+tc.db, func(t *testing.T) {
			app := &DdevApp{}
			require.Equal(t, tc.expected, app.determineStatus(map[string]string{"web": tc.web, "db": tc.db}))
		})
	}
}
