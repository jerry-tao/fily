package commands

import (
	"github.com/jerry-tao/fily/cmd/commands/sync"
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "fily",
	Short: "Fily is a file sync tool",
	Long:  `Fily is a file sync tool`,
}

func Execute() {
	rootCmd.AddCommand(
		sync.Command(),
	)
	cobra.CheckErr(rootCmd.Execute())
}
