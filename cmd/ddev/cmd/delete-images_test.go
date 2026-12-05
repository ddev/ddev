package cmd

import (
	"testing"

	ddevImages "github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/stretchr/testify/require"
)

// TestIsCurrentDdevImageTag checks that `ddev delete images` keeps the images
// the current version uses, even when the DB tag resolves to a release tag
// rather than versionconstants.BaseDBTag.
func TestIsCurrentDdevImageTag(t *testing.T) {
	origTag, origBranch := versionconstants.BaseDBTag, versionconstants.BaseDBTagBranch
	t.Cleanup(func() {
		versionconstants.BaseDBTag, versionconstants.BaseDBTagBranch = origTag, origBranch
	})
	versionconstants.BaseDBTag = "6741668817"

	require.True(t, isCurrentDdevImageTag(ddevImages.GetWebImage()))
	require.True(t, isCurrentDdevImageTag(ddevImages.GetWebImage()+"-myproject-built"))
	require.True(t, isCurrentDdevImageTag("postgres:17-myproject-built"))

	for _, branch := range []string{"v1.25.6", "20261120_some_branch"} {
		versionconstants.BaseDBTagBranch = branch
		dbImage := ddevImages.GetDBImage(nodeps.MariaDB, nodeps.MariaDB123)

		require.True(t, isCurrentDdevImageTag(dbImage), "branch %s: %s", branch, dbImage)
		require.True(t, isCurrentDdevImageTag(dbImage+"-myproject-built"), "branch %s", branch)

		require.False(t, isCurrentDdevImageTag(versionconstants.DBImg+"-mariadb-12.3:v1.25.5"), "branch %s", branch)
		require.False(t, isCurrentDdevImageTag(versionconstants.DBImg+"-mariadb-12.3:v1.25.5-myproject-built"), "branch %s", branch)
	}

	t.Setenv("DDEV_DOCKER_ORG", "ddevhq")
	dbImage := ddevImages.GetDBImage(nodeps.MariaDB, nodeps.MariaDB123)
	require.True(t, isCurrentDdevImageTag(dbImage), dbImage)
	require.True(t, isCurrentDdevImageTag(dbImage+"-myproject-built"), dbImage)
}
