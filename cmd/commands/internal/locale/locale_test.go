package locale

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestWrappedDiagnosticKeepsPath(t *testing.T) {
	cmd := &cobra.Command{Use: "fily"}
	Configure(cmd)
	err := fmt.Errorf("备份/mix.mp3: %w", errors.New("invalid output filename"))
	require.Equal(t, err.Error(), Error(cmd, err))
	require.NoError(t, cmd.PersistentFlags().Set("lang", "zh-CN"))
	require.Equal(t, "备份/mix.mp3: 输出文件名无效", Error(cmd, err))
}

func TestCommandLanguage(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"sync", "--help"}, "Sync files"},
		{[]string{"--lang", "zh-CN", "sync", "--help"}, "同步文件"},
		{[]string{"sync", "--lang=zh", "--help"}, "同步文件"},
		{[]string{"--lang", "en", "sync", "--help"}, "Sync files"},
	} {
		root := &cobra.Command{Use: "fily"}
		Configure(root)
		root.AddCommand(&cobra.Command{Use: "sync", Short: "Sync files", Run: func(*cobra.Command, []string) {}})
		buf := new(bytes.Buffer)
		root.SetOut(buf)
		root.SetArgs(test.args)
		require.NoError(t, root.Execute())
		require.Contains(t, buf.String(), test.want)
	}
}
