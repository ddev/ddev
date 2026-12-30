package cmd

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/util"
	asrt "github.com/stretchr/testify/assert"
)

// TestUtilityCdCmd runs `ddev utility cd` to see if it works.
func TestUtilityCdCmd(t *testing.T) {
	assert := asrt.New(t)
	ensureTestSiteListed(t, TestSites[0])
	bashScript := filepath.Join(globalconfig.GetGlobalDdevDir(), "commands/host/shells/ddev.sh")
	zshScript := filepath.Join(globalconfig.GetGlobalDdevDir(), "commands/host/shells/ddev.zsh")
	fishScript := filepath.Join(globalconfig.GetGlobalDdevDir(), "commands/host/shells/ddev.fish")
	// Shows help
	out, err := exec.RunHostCommand(DdevBin, "utility", "cd", TestSites[0].Name)
	assert.NoError(err)
	assert.Contains(out, bashScript)
	assert.Contains(out, zshScript)
	assert.Contains(out, fishScript)
	// Shows help
	out, err = exec.RunHostCommand(DdevBin, "utility", "cd", "does-not-exist-"+util.RandString(4))
	assert.NoError(err)
	assert.Contains(out, bashScript)
	assert.Contains(out, zshScript)
	assert.Contains(out, fishScript)
	// Shows help
	out, err = exec.RunHostCommand(DdevBin, "utility", "cd")
	assert.NoError(err)
	assert.Contains(out, bashScript)
	assert.Contains(out, zshScript)
	assert.Contains(out, fishScript)
	// Returns the path to the project
	out, err = exec.RunHostCommand(DdevBin, "utility", "cd", TestSites[0].Name, "--get-approot")
	assert.NoError(err)
	assert.Equal(strings.TrimRight(out, "\n"), TestSites[0].Dir)
	// Returns list of projects for autocompletion
	out, err = exec.RunHostCommand(DdevBin, "utility", "cd", "--list")
	assert.NoError(err)
	projects, err := ddevapp.GetProjects(false)
	assert.NoError(err)
	for _, project := range projects {
		assert.Contains(out, project.Name)
	}
}
