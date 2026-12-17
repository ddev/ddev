package cmd

import (
	"github.com/ddev/ddev/pkg/versionconstants"
	"io"
	"os"
	"path/filepath"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

// UtilityTestCmd implements the ddev utility test command
var UtilityTestCmd = &cobra.Command{
	Use:     "test",
	Short:   "Run diagnostics on DDEV using the embedded test_ddev.sh script",
	Example: "ddev utility test",
	Run: func(_ *cobra.Command, args []string) {
		if len(args) != 0 {
			util.Failed("This command takes no additional arguments")
		}
		app, err := ddevapp.GetActiveApp("")
		if err != nil {
			util.Failed(err.Error())
		}
		err = os.Chdir(app.AppRoot)
		if err != nil {
			util.Failed("Unable to change directory to project root %s: %v", app.AppRoot, err)
		}

		bashPath := util.FindBashPath()
		if nodeps.IsWindows() && !fileutil.FileExists(bashPath) {
			util.Failed("%s does not exist, please install git-bash to use 'ddev utility test'", bashPath)
		}

		// A fixed name in the global DDEV directory, so support can always
		// ask for the same file.
		outputPath := filepath.Join(globalconfig.GetGlobalDdevDir(), "ddev-utility-test.txt")
		outputFilename := filepath.ToSlash(outputPath)

		util.Success("Please make sure you have already looked at troubleshooting guide:")
		util.Success("%s", versionconstants.DocsURL("users/usage/troubleshooting/"))
		util.Success("Simple things to check:\n* Use latest stable DDEV version\n* ddev poweroff\n* Restart Docker Provider\n* Reboot computer\n* Temporarily disable VPN and firewall\n* Remove customizations like 'docker-compose.*.yaml' and PHP/Apache/Nginx config while debugging.")

		output.UserOut.Printf("Resulting output will be written to:\n%s\nfile://%s\nFor support in Discord or the issue queue, attach this file rather than pasting its contents.", outputFilename, outputFilename)

		activeApps := ddevapp.GetActiveProjects()
		if len(activeApps) > 0 {
			y := util.Confirm("OK to stop running projects? This does no harm, they will be restarted")
			if !y {
				util.Warning("Exiting, no permission given to poweroff")
				os.Exit(3)
			}
		}
		util.Success("Doing ddev poweroff but will restart projects at completion")
		ddevapp.PowerOff()

		// Open the report only now, so cancelling keeps the previous one. Chmod
		// because O_CREATE sets the mode only on a new file.
		f, err := os.OpenFile(outputPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
		if err == nil {
			err = f.Chmod(0600)
		}
		if err != nil {
			util.Failed("Failed to create output file %s: %v", outputPath, err)
		}
		defer f.Close()

		scriptPath, removeScript, err := writeEmbeddedScript("test_ddev.sh")
		if err != nil {
			util.Failed("Failed to write test_ddev.sh to a temporary file: %v", err)
		}
		c := []string{scriptPath, outputFilename}
		util.Debug("Running %s %v", bashPath, c)

		// Use MultiWriter to write to both file and stdout
		mw := io.MultiWriter(os.Stdout, f)

		testErr := exec.RunInteractiveCommandWithOutput(bashPath, c, mw)
		removeScript()
		util.Success("\n\n==== Restarting previously-running DDEV projects====")
		for _, app := range activeApps {
			_ = app.Start()
		}
		util.Success("Output file written to:\n%s\nfile://%s\nFor support in Discord or the issue queue, attach this file rather than pasting its contents.", outputFilename, outputFilename)
		if testErr != nil {
			util.Failed("Failed running test_ddev.sh: %v\n. You can run it manually with `curl -sL -O https://raw.githubusercontent.com/ddev/ddev/main/cmd/ddev/cmd/scripts/test_ddev.sh && bash test_ddev.sh`", testErr)
		}
	},
}

func registerUtilityTestCmd() {
	UtilityCmd.AddCommand(UtilityTestCmd)
}
