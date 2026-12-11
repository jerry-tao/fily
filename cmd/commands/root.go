package commands

import (
	"github.com/jerry-tao/fily/cmd/commands/sync"
	"github.com/jerry-tao/fily/pkg"
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:     "fily",
	Short:   "Fily is a file sync tool",
	Long:    `Fily is a file sync tool`,
	Version: pkg.VersionString(),
}

func Execute() {
	rootCmd.SetVersionTemplate("{{.Version}}\n")
	rootCmd.AddCommand(
		sync.Command(),
		&cobra.Command{
			Use:   "version",
			Short: "Print the Fily version and Git commit",
			Args:  cobra.NoArgs,
			Run:   func(cmd *cobra.Command, args []string) { pkg.PrintVersion() },
		},
	)
	cobra.CheckErr(rootCmd.Execute())
}
