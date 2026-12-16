package cmd

import (
	"os"

	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
)

// UtilityMutagenCmd implements the ddev utility mutagen command
var UtilityMutagenCmd = &cobra.Command{
	Use:         "mutagen",
	Annotations: map[string]string{NoDockerCommand: "true"},
	Short:       "Allows access to any Mutagen command",
	FParseErrWhitelist: cobra.FParseErrWhitelist{
		UnknownFlags: true,
	},

	Long: "This passes through any Mutagen command to the embedded Mutagen itself. See Mutagen docs at https://mutagen.io/documentation/introduction",
	Example: `ddev utility mutagen sync list
ddev utility mutagen daemon stop
ddev utility mutagen
ddev ut mutagen sync list
`,
	Run: func(_ *cobra.Command, args []string) {
		mutagenPath := globalconfig.GetMutagenPath()
		_, err := os.Stat(mutagenPath)
		if err != nil {
			util.Warning("Mutagen does not seem to be set up in %s, not executing command", mutagenPath)
			return
		}
		out, err := exec.RunHostCommand(mutagenPath, os.Args[3:]...)
		output.UserOut.Printf("%s", out)
		if err != nil {
			util.Failed("Error running '%s %v': %v", globalconfig.GetMutagenPath(), args, err)
		}
	},
}

func registerUtilityMutagenCmd() {
	UtilityCmd.AddCommand(UtilityMutagenCmd)
}
