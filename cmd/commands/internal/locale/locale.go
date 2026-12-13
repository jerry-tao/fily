// Package locale selects the language of human-readable CLI output.
// Command names, arguments and the default English output remain stable.
package locale

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func Chinese(cmd *cobra.Command) bool {
	lang, _ := cmd.Root().PersistentFlags().GetString("lang")
	return lang == "zh" || lang == "zh-CN"
}

func Text(cmd *cobra.Command, en, zh string) string {
	if Chinese(cmd) {
		return zh
	}
	return en
}

// Keep paths and unrecognized diagnostics intact.
func Error(cmd *cobra.Command, err error) string {
	if !Chinese(cmd) {
		return err.Error()
	}
	if cause := errors.Unwrap(err); cause != nil && strings.HasSuffix(err.Error(), cause.Error()) {
		return strings.TrimSuffix(err.Error(), cause.Error()) + Error(cmd, cause)
	}
	switch err.Error() {
	case "invalid backup key: use fily sync key":
		return "备份密钥无效，请使用 fily sync key 生成密钥"
	case "existing backup uses a different encryption mode":
		return "已有备份使用了不同的加密方式"
	case "missing backup source directory":
		return "缺少备份源目录"
	case "file size or checksum does not match metadata":
		return "文件大小或校验和与元数据不符"
	case "invalid Fily v2 header or object type":
		return "Fily v2 文件头或对象类型无效"
	case "invalid backup retention":
		return "备份保留策略无效"
	case "invalid v2 file metadata":
		return "v2 文件元数据无效"
	case "file metadata too large":
		return "文件元数据过大"
	case "invalid output filename":
		return "输出文件名无效"
	case "cannot restore a directory as a file":
		return "不能将目录恢复为文件"
	case "unexpected trailing index data":
		return "索引末尾有多余的数据"
	case "backup index missing from populated v2 backup":
		return "已有的 v2 备份缺少索引"
	case "invalid ZIP path":
		return "ZIP 文件路径无效"
	}
	var expected, actual int
	if _, parseErr := fmt.Sscanf(err.Error(), "accepts %d arg(s), received %d", &expected, &actual); parseErr == nil {
		return fmt.Sprintf("需要 %d 个参数，实际收到 %d 个", expected, actual)
	}
	if _, parseErr := fmt.Sscanf(err.Error(), "requires at least %d arg(s), only received %d", &expected, &actual); parseErr == nil {
		return fmt.Sprintf("至少需要 %d 个参数，实际收到 %d 个", expected, actual)
	}
	return err.Error()
}

var descriptions = map[string]string{
	"fily":       "Fily 文件同步与备份工具",
	"sync":       "同步文件",
	"bench":      "测试压缩和加密速度",
	"decrypt":    "解密文件",
	"index":      "查看备份索引",
	"key":        "生成备份密钥",
	"restore":    "恢复备份文件",
	"version":    "显示 Fily 版本和 Git 提交号",
	"help":       "查看命令帮助",
	"completion": "生成命令行补全脚本",
}

func Configure(root *cobra.Command) {
	root.PersistentFlags().String("lang", "en", "output language (en, zh-CN)")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		lang, _ := root.PersistentFlags().GetString("lang")
		if lang != "en" && !Chinese(cmd) {
			return fmt.Errorf("unsupported language %q (en, zh-CN)", lang)
		}
		return nil
	}

	help, usage := root.HelpFunc(), root.UsageFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if !Chinese(cmd) || descriptions[cmd.Name()] == "" {
			help(cmd, args)
			return
		}
		fmt.Fprintln(cmd.OutOrStdout(), descriptions[cmd.Name()])
		fmt.Fprintln(cmd.OutOrStdout())
		fmt.Fprint(cmd.OutOrStdout(), cmd.UsageString())
	})
	root.SetUsageFunc(func(cmd *cobra.Command) error {
		if !Chinese(cmd) || descriptions[cmd.Name()] == "" {
			return usage(cmd)
		}
		w := cmd.OutOrStderr()
		fmt.Fprintln(w, "用法")
		if cmd.Runnable() {
			fmt.Fprintln(w, " ", strings.ReplaceAll(cmd.UseLine(), "[flags]", "[选项]"))
		}
		if cmd.HasAvailableSubCommands() {
			fmt.Fprintln(w, " ", cmd.CommandPath(), "[命令]")
			fmt.Fprintln(w, "\n可用命令")
			for _, sub := range cmd.Commands() {
				if sub.IsAvailableCommand() || sub.Name() == "help" {
					label := descriptions[sub.Name()]
					if label == "" {
						label = sub.Short
					}
					fmt.Fprintf(w, "  %-14s %s\n", sub.Name(), label)
				}
			}
		}
		fmt.Fprintln(w, "\n选项")
		if cmd.Flags().Lookup("config") != nil {
			fmt.Fprintln(w, "  -c, --config string   同步配置文件或恢复密钥文件")
		}
		fmt.Fprintln(w, "      --lang string     输出语言（en、zh-CN），默认 en")
		fmt.Fprintln(w, "  -h, --help            显示帮助")
		if cmd.Version != "" {
			fmt.Fprintln(w, "  -v, --version         显示版本")
		}
		return nil
	})
}
