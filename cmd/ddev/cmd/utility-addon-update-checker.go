package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	osexec "os/exec"
	"strings"
	"time"

	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

// The ddev.com URL redirects to GitHub, and a redirected request has no GitHub token,
// so it is only the fallback.
var addonUpdateCheckerURLs = []string{
	"https://raw.githubusercontent.com/ddev/ddev-addon-template/main/.github/scripts/update-checker.sh",
	"https://ddev.com/s/addon-update-checker.sh",
}

// AddonUpdateCheckerCmd implements the "ddev utility addon-update-checker" command
var AddonUpdateCheckerCmd = &cobra.Command{
	Use:         "addon-update-checker",
	Annotations: map[string]string{NoDockerCommand: "true"},
	Args:        cobra.NoArgs,
	Short:       "Run the DDEV add-on update checker script (for add-on developers)",
	Long: `Fetch and run the DDEV add-on update checker script, also available at https://ddev.com/s/addon-update-checker.sh
This is a tool for add-on developers to verify their add-on's scripts and tooling are up to date.

If the target directory contains install.yaml, the checker runs there. Otherwise, it scans immediate
subdirectories for install.yaml and runs the checker in each one, which is useful when working in a
workspace with multiple add-ons checked out alongside each other.`,
	Example: `# Run in current directory (must contain install.yaml, or subdirs must)
ddev utility addon-update-checker

# Run in a specific add-on directory
ddev ut addon-update-checker -d /path/to/my-addon

# Run across all add-ons in a workspace
ddev ut addon-update-checker -d /path/to/my-addons-workspace
`,
	Run: func(cmd *cobra.Command, args []string) {
		bashPath := util.FindBashPath()

		var script string
		for i, url := range addonUpdateCheckerURLs {
			var err error
			script, err = fetchScript(cmd.Context(), url)
			if err == nil {
				break
			}
			if i == len(addonUpdateCheckerURLs)-1 {
				util.Failed("Unable to fetch update checker script: %v", err)
			}
			util.Warning("Unable to fetch update checker script, trying fallback: %v", err)
		}

		rootDir := cmd.Flag("dir").Value.String()
		if rootDir == "" {
			var err error
			rootDir, err = os.Getwd()
			if err != nil {
				util.Failed("Unable to determine current directory: %v", err)
			}
		}

		hostCmd := exec.HostCommand(bashPath, "-s")
		hostCmd.Stdin = strings.NewReader(script)
		hostCmd.Stdout = os.Stdout
		hostCmd.Stderr = os.Stderr
		hostCmd.Dir = rootDir

		if err := hostCmd.Run(); err != nil {
			if exiterr, ok := errors.AsType[*osexec.ExitError](err); ok {
				output.UserErr.Exit(exiterr.ExitCode())
			}
			util.Failed("Unable to run update checker script: %v", err)
		}
	},
}

// fetchScript returns the body of url.
func fetchScript(ctx context.Context, url string) (string, error) {
	resp, err := util.GetWithRetry(ctx, util.NewRetryClient(2, 30*time.Second), url)
	if err != nil {
		return "", err
	}
	defer util.CheckClose(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected HTTP status downloading %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func registerUtilityAddonUpdateCheckerCmd() {
	AddonUpdateCheckerCmd.Flags().StringP("dir", "d", "", "Directory of the add-on to check, or a workspace containing multiple add-on directories (defaults to current directory)")
	UtilityCmd.AddCommand(AddonUpdateCheckerCmd)
}
