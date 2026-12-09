package cmd

import (
	"os"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/util"
	"github.com/manifoldco/promptui"
	"github.com/spf13/cobra"
)

// For single remove only: remove db and related data
var removeData bool

// Stop all projects (but not available with -a
var stopAll bool

// Create a snapshot during remove (default to false with regular remove, default to true with rm --remove-data
var createSnapshot bool

// stopOmitSnapshot forces omission of snapshot during stop --remove-data
var stopOmitSnapshot bool

// Stop the ddev-ssh-agent
var stopSSHAgent bool

var unlist bool

// DdevStopCmd represents the remove command
var DdevStopCmd = &cobra.Command{
	ValidArgsFunction: ddevapp.GetProjectNamesFunc("active", 0),
	Use:               "stop [projectname ...]",
	Aliases:           []string{"rm", "remove"},
	Short:             "Stop and remove the containers of a project. Does not lose or harm anything unless you add --remove-data.",
	Long: `Stop and remove the containers of a project. You can run 'ddev stop'
from a project directory to stop/remove that project, or you can stop/remove projects in
any directory by running 'ddev stop projectname [projectname ...]' or 'ddev stop -a'.

By default, stop is a non-destructive operation and will leave database
contents intact. It never touches your code or files directories.

To remove database contents and global listing,
use "ddev delete" or "ddev stop --remove-data".

To snapshot the database on stop, use "ddev stop --snapshot"; A snapshot is automatically created on
"ddev stop --remove-data" unless you use "ddev stop --remove-data --omit-snapshot".
`,
	Example: `ddev stop
ddev stop proj1 proj2 proj3
ddev stop --all
ddev stop --all --stop-ssh-agent
ddev stop --remove-data`,
	Run: func(cmd *cobra.Command, args []string) {
		if createSnapshot && stopOmitSnapshot {
			util.Failed("Illegal option combination: --snapshot and --omit-snapshot:")
		}

		selectFlag, err := cmd.Flags().GetBool("select")

		if err != nil {
			util.Failed(err.Error())
		}

		if selectFlag {
			activeProjects := ddevapp.GetActiveProjects()

			if len(activeProjects) == 0 {
				util.Warning("No project is currently running")
				os.Exit(0)
			}

			activeProjectNames := ddevapp.ExtractProjectNames(activeProjects)

			prompt := promptui.Select{
				Label: "Running projects",
				Items: activeProjectNames,
				Templates: &promptui.SelectTemplates{
					Label: "{{ . | cyan }}:",
				},
			}

			_, projectName, err := prompt.Run()

			if err != nil {
				util.Failed(err.Error())
			}

			args = append(args, projectName)
		}

		// Skip project validation if --unlist is provided
		originalRunValidateConfig := ddevapp.RunValidateConfig
		ddevapp.RunValidateConfig = !unlist
		projects, err := getRequestedProjects(args, stopAll)
		ddevapp.RunValidateConfig = originalRunValidateConfig

		if err != nil {
			util.Failed("Failed to get project(s): %v", err)
		}
		if len(projects) > 0 {
			instrumentationApp = projects[0]
		}

		// Iterate through the list of projects built above, removing each one.
		for _, project := range projects {
			status, _ := project.SiteStatus()
			if status == ddevapp.SiteStopped {
				util.Success("Project %s is already stopped.", project.GetName())
			}

			// We do the snapshot if either --snapshot or --remove-data UNLESS omit-snapshot is set
			doSnapshot := (createSnapshot || removeData) && !stopOmitSnapshot
			if err := project.Stop(removeData, doSnapshot); err != nil {
				util.Failed("Failed to stop project %s: \n%v", project.GetName(), err)
			}
			if unlist {
				if err := ddevapp.TerminateMutagenSync(project); err != nil {
					util.Failed("Unable to terminate Mutagen sync for project %s: %v", project.Name, err)
				}
				project.RemoveGlobalProjectInfo()
			}

			util.Success("Project %s has been stopped.", project.GetName())
		}

		// Clear the router healthcheck to ensure status reflects current state
		err = ddevapp.ClearRouterHealthcheck()
		if err != nil {
			util.Warning("Failed to clear router healthcheck: %v", err)
		}

		if stopSSHAgent {
			if err := ddevapp.RemoveSSHAgentContainer(); err != nil {
				util.Error("Failed to remove ddev-ssh-agent: %v", err)
			}
		}
	},
}

func registerStopCmd() {
	DdevStopCmd.Flags().BoolVarP(&removeData, "remove-data", "R", false, "Remove stored project data (MySQL, logs, etc.)")
	DdevStopCmd.Flags().BoolVarP(&createSnapshot, "snapshot", "S", false, "Create database snapshot")
	DdevStopCmd.Flags().BoolVarP(&stopOmitSnapshot, "omit-snapshot", "O", false, "Omit/skip database snapshot")
	DdevStopCmd.Flags().BoolP("select", "s", false, "Interactively select a project to stop")
	err := StartCmd.Flags().MarkHidden("select")
	if err != nil {
		util.Warning("Unexpected error marking flag as hidden: %v", err)
	}
	err = StartCmd.Flags().MarkDeprecated("select", "Use tabbed autocompletion instead.")
	if err != nil {
		util.Warning("Unexpected error marking flag as deprecated: %v", err)
	}

	DdevStopCmd.Flags().BoolVarP(&stopAll, "all", "a", false, "Stop and remove all running or container-stopped projects and remove from global projects list")
	DdevStopCmd.Flags().BoolVarP(&stopSSHAgent, "stop-ssh-agent", "", false, "Stop the ddev-ssh-agent container")
	DdevStopCmd.Flags().BoolVarP(&unlist, "unlist", "U", false, "Remove the project from global project list, it won't show in ddev list until started again")

	RootCmd.AddCommand(DdevStopCmd)
}
