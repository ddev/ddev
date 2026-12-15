package cmd

import (
	"regexp"
	"testing"

	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/stretchr/testify/require"
)

// TestUtilityMatchConstraintCmd checks to see match-constraint behaves as expected
// @see https://github.com/Masterminds/semver#checking-version-constraints
func TestUtilityMatchConstraintCmd(t *testing.T) {
	out, err := exec.RunHostCommand(DdevBin, "utility", "match-constraint", "-h")
	require.NoError(t, err, "Match constraint should not have errored for help, out='%s'", out)
	require.Contains(t, out, "Check if the currently installed ddev matches the specified version constraint")

	constraint := ">= 1.twentythree"
	out, err = exec.RunHostCommand(DdevBin, "utility", "match-constraint", constraint)
	require.Error(t, err, "Match constraint should have errored for %s, out='%s'", constraint, out)
	require.Contains(t, out, "constraint is not valid")

	// Check against NOT nonexistent version
	constraint = "!= v1.23.9999"
	out, err = exec.RunHostCommand(DdevBin, "utility", "match-constraint", constraint)
	require.NoError(t, err, "Match constraint should not have errored for %s, out='%s'", constraint, out)

	if !regexp.MustCompile(`^v[0-9]+\.`).MatchString(versionconstants.DdevVersion) {
		t.Skipf("Skipping check for semver because DDEV version doesn't start with any valid version tag, it's '%v'", versionconstants.DdevVersion)
	}

	constraint = ">= 1.0"
	out, err = exec.RunHostCommand(DdevBin, "utility", "match-constraint", constraint)
	require.NoError(t, err, "Match constraint should not have errored for %s, out='%s'", constraint, out)

	constraint = "< 1.0"
	out, err = exec.RunHostCommand(DdevBin, "utility", "match-constraint", constraint)
	require.Error(t, err, "Match constraint should have errored for %s, out='%s'", constraint, out)
}
