package cmd

import (
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

// If downloadAll is true, we'll download all images for all projects
var downloadAll bool

// UtilityDownloadImagesCmd implements the ddev utility download-images command
var UtilityDownloadImagesCmd = &cobra.Command{
	ValidArgsFunction: ddevapp.GetProjectNamesFunc("all", 0),
	Use:               "download-images [projectname ...]",
	Short:             "Download all images required by DDEV",
	Example: `ddev utility download-images
ddev utility download-images <project-name>
ddev utility download-images --all
`,
	Run: func(_ *cobra.Command, args []string) {
		if len(args) > 0 && downloadAll {
			util.Failed("Cannot specify project name with --all")
		}

		if globalconfig.DdevGlobalConfig.IsMutagenEnabled() {
			err := ddevapp.DownloadMutagenIfNeeded()
			if err != nil {
				util.Warning("Unable to download Mutagen: %v", err)
			}
		}

		var additionalImages []types.ServiceConfig

		// Skip project validation
		originalRunValidateConfig := ddevapp.RunValidateConfig
		ddevapp.RunValidateConfig = false
		projects, err := getRequestedProjects(args, downloadAll)
		ddevapp.RunValidateConfig = originalRunValidateConfig

		if err != nil {
			util.Success("Downloading basic images")
			additionalImages = []types.ServiceConfig{
				// Pull the default web and db images
				{Image: docker.GetWebImage()},
				{Image: docker.GetDBImage(nodeps.MariaDB, nodeps.MariaDBDefaultVersion)},
			}
		} else {
			var projectNames []string
			for _, app := range projects {
				projectNames = append(projectNames, app.Name)
				_ = app.DockerEnv()
				err = app.WriteDockerComposeYAML()
				if err != nil {
					util.Failed("Failed to run `docker-compose config` for '%s': %v", app.Name, err)
				}
				appImages, err := app.FindAllImages()
				if err != nil {
					util.Failed("Failed to get images for '%s': %v", app.Name, err)
				}
				additionalImages = append(additionalImages, appImages...)
			}
			util.Success("Downloading images for %s", strings.Join(projectNames, ", "))
		}

		err = ddevapp.PullBaseContainerImages(additionalImages, true)
		if err != nil {
			util.Failed("Failed to pull DDEV images: %v", err)
		}

		util.Success("Successfully downloaded DDEV images")
	},
}

func registerUtilityDownloadImagesCmd() {
	UtilityDownloadImagesCmd.Flags().BoolVarP(&downloadAll, "all", "a", false, "Download all images for all projects")
	UtilityCmd.AddCommand(UtilityDownloadImagesCmd)
}
