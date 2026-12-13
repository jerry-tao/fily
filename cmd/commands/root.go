package commands

import (
	"fmt"
	"os"

	"github.com/jerry-tao/fily/cmd/commands/internal/locale"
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
	locale.Configure(rootCmd)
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
	rootCmd.SilenceErrors = true
	rootCmd.SilenceUsage = true
	cmd, err := rootCmd.ExecuteC()
	if err != nil {
		fmt.Fprintln(os.Stderr, locale.Text(rootCmd, "Error:", "错误："), locale.Error(rootCmd, err))
		if cmd != nil {
			fmt.Fprintln(os.Stderr, cmd.UsageString())
		}
		os.Exit(1)
	}
}
