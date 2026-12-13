<h1 align="center">
  <img src="web/src/app/icon.svg" width="64" height="64" alt=""><br>
  Fily
</h1>

<p align="center"><strong>文件留在原处，重要的多存几份。</strong></p>

<p align="center">
  <a href="#快速开始">快速开始</a> ·
  <a href="#加密备份到网盘">加密备份到网盘</a> ·
  <a href="#恢复文件">恢复文件</a> ·
  <a href="#命令行">命令行</a> ·
  <a href="#开发与构建">开发与构建</a> ·
  <a href="#许可证">Apache 2.0</a>
</p>

Fily 是一款面向个人和家庭的文件管理与备份工具。家里有一台 Windows 电脑或 Mac 就能用，无需安装专用的 NAS 系统、格式化硬盘或配置 RAID。

同一块硬盘上，可能有 2 TB 可以重新下载的电影，也有 20 GB 记录孩子成长的照片。用 Fily，你可以把照片备份到另一块硬盘，再加密一份交给网盘客户端同步。电影照样能在 Fily 里看，不必额外占用 2 TB 备份空间。

**每个文件夹备份几份、放在哪里，都由你决定。** 同一个文件夹可以备份到多块硬盘，每份都能单独选择是否加密。下例中的 D 盘和 E 盘位于两块不同的硬盘上。

| 原文件夹 | 另一块硬盘 | 网盘客户端的本地同步目录 |
| --- | --- | --- |
| `D:\家庭照片` | `E:\备份\家庭照片`，可直接打开 | `C:\网盘\Fily\家庭照片`，加密 |
| `D:\工作文档` | `E:\备份\工作文档`，可直接打开 | 不同步 |
| `D:\电影` | 不备份 | 不同步 |

Fily 直接使用已有的文件夹，无需移动原文件。原件和未加密的副本都保留原来的文件名和目录结构。即使退出 Fily，也能用文件资源管理器或 Finder 直接打开它们。

## 快速开始

### 安装桌面版

下表链接指向最新正式版。其他版本和 `SHA256SUMS` 校验文件见 [GitHub Releases](https://github.com/jerry-tao/fily/releases)。首个正式版发布前，可从 [GitHub Actions](https://github.com/jerry-tao/fily/actions/workflows/desktop.yml) 下载测试包，或[自行构建](#构建桌面安装包)。

| 平台 | 安装方法 |
| --- | --- |
| [下载 Windows x64（.exe）](https://github.com/jerry-tao/fily/releases/latest/download/Fily-Windows-x64-Setup.exe) | 运行安装程序，安装后从开始菜单启动。 |
| [下载 macOS Apple 芯片版（.dmg）](https://github.com/jerry-tao/fily/releases/latest/download/Fily-macOS-arm64.dmg) | 打开磁盘映像，将 `Fily.app` 拖入「应用程序」后启动。 |

Windows 安装包尚未签名，macOS 应用未经 Apple 公证，系统可能会提示无法验证开发者。安装只需下载对应平台的一个文件。

首次启动时，Fily 会在默认浏览器中打开本机工作空间。按提示创建管理员账户即可。界面支持简体中文和英文。

关闭浏览器后，Fily 会继续在后台运行。点击菜单栏或系统托盘里的 Fily 图标，可以重新「打开工作空间」，也可以勾选「登录时自动启动」。

### 把照片备份到另一块硬盘

Fily 把你选来管理的文件夹称为**存储桶**。桌面版里的「服务器目录」就是这台电脑上的文件夹。

1. 在「存储桶」里点击「新建存储桶」，名称填「家庭照片」，在「服务器目录」选择已有的 `D:\家庭照片`。
2. 点击「添加备份地址」，在另一块硬盘上新建并选择空文件夹 `E:\备份\家庭照片`。先不勾选「加密」。
3. 点击「保存存储桶」。Fily 会自动开始首次同步。在「仪表盘」看到「备份同步完成」后，去 E 盘打开一张照片，确认副本可用。

之后默认每天 00:00 同步。若电脑夜间关机，可以在「设置 → 任务调度 → 备份同步」调整时间，也可以接好移动硬盘后点击「立即备份」。同步时请保持 Fily 运行。

只想管理电影时，另建一个存储桶，选好电影文件夹，留空备份地址即可。

> [!IMPORTANT]
> **默认同步只保留最新状态。** 删除原照片后，下次同步也会从备份中移除它。批量整理前，建议先[设置密钥](#加密备份到网盘)，再到存储桶列表点击「创建手动快照」。快照会单独保留整理前的文件，后续自动同步不会改动它。

## 加密备份到网盘

要给同一批照片再留一份异地备份，只需在原存储桶里添加第二个地址。Fily 在本机加密文件和目录索引，网盘客户端负责上传。

1. 打开「设置 → 密钥管理」，点击「新建密钥」，下载并保存后确认启用。已有密钥时，点击「导出当前密钥」留存。
2. 编辑「家庭照片」存储桶，点击「添加备份地址」。在网盘客户端的本地同步目录里新建空文件夹，例如 `C:\网盘\Fily\家庭照片`，选中它并勾选「加密」，再保存。
3. 等待 Fily 备份完成和网盘客户端上传完成。确认网盘同步了整个备份目录，包括隐藏的 `.sync/` 和存放密文的 `fily-v2-objects/`。如果客户端跳过隐藏目录，请先调整同步规则。

> [!WARNING]
> **把密钥与备份分开保存。** 不要把密钥放进同一个网盘同步目录。手动快照和自动加密备份共用全局密钥。丢失原密钥后，重新生成密钥也无法解密旧备份。

## 恢复文件

**未加密的备份**可以直接从备份盘复制回来。

**加密备份和手动快照**只需要完整的备份目录和当时的密钥。原电脑坏了，也可以在另一台电脑上安装 Fily 后恢复。

1. 如果备份在网盘上，先把整个备份目录下载到本机。点击工作空间右上角的「解密」，选择「服务器备份」。
2. 选择包含 `.sync` 的那一级目录。默认使用当前全局密钥，也可以选择备份时保存的密钥文件。
3. 点击「读取目录」，按原文件名搜索，点击文件旁的「解密」并下载。要取回全部文件，可选「整份解密为 ZIP」。

**建议第一次备份后就试一次恢复。** 从网盘把备份下载到新目录，用单独保存的密钥恢复一张照片，确认能找到并打开它。

如果手头只有一个加密的 `.bin` 文件，可以用「上传文件解密」和原密钥单独恢复它，无需目录索引。更多操作见[文件和备份指南](web/README.md#文件和备份)。

## 日常使用

- **文件管理** · 在「文件浏览」上传、下载和预览文件，在仪表盘查看重复文件和相似图片的检测结果。
- **照片** · 在「设置 → 照片来源」勾选存储桶，按日期或城市浏览。桌面版内置人脸识别模型，可按需开启[本地人物识别](web/README.md#本地人物识别)。
- **影视和音乐** · 把已有文件夹加入影视库或音乐库，浏览海报、播放剧集、按专辑或歌单听歌。媒体来源和备份地址可以分别设置。
- **系统信息** · 在侧栏查看各磁盘的剩余空间、CPU 和内存占用。反馈问题时，可在「Fily 服务」旁找到当前构建的提交号。

<details>
<summary>目录选择、迁移与应用数据位置</summary>

- 每个备份地址使用独立目录，不能与原文件夹或其他备份目录重叠、相互包含。首次明文备份须选择空目录。更改加密方式时请换用新目录。
- 原文件夹根目录的 `.fily-bucket-id` 用于识别原盘，迁移时请一并移动。标记缺失或不匹配时，Fily 会暂停该存储桶的索引和同步。移除存储桶会保留原文件，移除备份地址也会保留已有副本。
- Fily 跳过源目录中的隐藏文件和隐藏目录、符号链接及其他特殊文件。备份目录里的 `.sync/` 保存索引等信息，请保留它。
- 明文同步会先暂存并校验本次新增和修改的文件，再替换旧副本。请为这些文件预留空间。
- 桌面版将账户、索引、设置和日志放在下列目录中。更改程序安装位置不会移动这些数据。

| 平台 | 应用数据目录 |
| --- | --- |
| Windows | `%LOCALAPPDATA%\Fily\Data\` |
| macOS | `~/Library/Application Support/Fily/` |

Windows 默认安装到 `%LOCALAPPDATA%\Programs\Fily`，首次安装也可选择新的或空的可写目录。升级前请从托盘「退出 Fily」。托盘语言可以单独切换。

</details>

## 命令行

命令行工具可独立执行备份和恢复。安装 Go 1.23 或更高版本后，在仓库根目录运行以下命令。

```sh
go run ./cmd --lang zh-CN sync --help
go run ./cmd sync key
```

在仓库外创建 `backup.json`，用 `location` 指定源目录，在 `target` 数组中为每个备份目录填写一个带 `location` 字段的对象。

- 需要加密时，在对应目标设置 `"encrypted": true`。将上一步输出中 `Key:` 后的 Base64 字符串填入 `encrypt.key`，并将这串字符单独保存为 `recovery.txt`。
- 只做明文备份时，可以跳过密钥生成，省略 `encrypt` 配置和加密目标。

请将密钥和含密钥的配置文件保存在源目录、备份目录和代码仓库之外。把下方路径替换为实际路径。

```sh
go run ./cmd sync -c /path/to/backup.json
go run ./cmd sync index -c /path/to/recovery.txt /path/to/backup
go run ./cmd sync restore -c /path/to/recovery.txt /path/to/backup /path/to/restored
```

后两条命令分别列出和恢复加密备份的内容。也可以用工作空间导出的密钥文件或含 `encrypt.key` 的 JSON 配置替代 `recovery.txt`。

<details>
<summary>历史版本、校验和恢复选项</summary>

每个目标可以单独配置以下字段。

| 字段 | 含义 |
| --- | --- |
| `version` | `0` 只保留最新状态，正整数表示额外保留的历史版本数，`-1` 保留全部历史。 |
| `verify` | 设为 `true` 会逐一读取并校验将要复用的备份文件，增加磁盘读取量。默认检查目标大小和修改时间，发现异常时校验或重建。 |

旧清单首次同步时会校验已有副本。源文件的校验值缓存仍按文件大小和修改时间复用。

Fily 的 v2 备份格式使用 Tink 的 AES-GCM-HKDF 流式认证加密保护文件和索引，当前恢复工具不支持读取 v1 备份。命令行恢复会在目标盘暂存整份明文，校验完成后才替换同名文件。建议恢复到空间充足的新目录。若文件名仅大小写不同，请选择区分大小写的文件系统。

已安装命令行工具时，可用 `fily` 代替 `go run ./cmd`。默认语言为英文，支持 `--lang zh-CN` 和 `--lang en`。运行 `fily --version` 或 `fily version` 可查看版本和完整提交号。

</details>

## 开发与构建

```sh
git clone https://github.com/jerry-tao/fily.git
cd fily
```

### 运行独立服务

在 macOS 或 Linux 上先安装 libvips 开发库，然后在仓库根目录启动 Go 服务。

```sh
go run ./cmd/server --path="$HOME/.fily"
```

独立服务默认在 `127.0.0.1:8000` 提供 API 和 WebDAV。可以用 `--listen` 修改地址。服务会自动创建数据目录，省略 `--path` 时使用当前工作目录。请按 [Web 工作空间指南](web/README.md#本地启动)另行启动 Next.js 前端。桌面安装包已包含前端和后端。

### 构建桌面安装包

打开 GitHub Actions 的 [Desktop installers](https://github.com/jerry-tao/fily/actions/workflows/desktop.yml)，选择 **Run workflow**。默认只打包和测试，完成后在 **Artifacts** 下载并解压 `Fily-macos` 或 `Fily-windows`。维护者可以勾选 **Create a draft release** 生成[发布草稿](packaging/desktop/README.md#发布桌面版)。

本地构建需要 Go 1.23+、Node.js 22.13+、Python 3.9+。从仓库根目录运行对应命令。

| 构建目标 | 额外依赖 | 命令 |
| --- | --- | --- |
| macOS，当前 CPU 架构 | Xcode 命令行工具和下方 Homebrew 依赖 | `python3 packaging/desktop/build.py macos` |
| Windows x64 | curl、CMake、Ninja、NSIS 3、64 位 MinGW-w64，确保 `gcc`、`g++`、`windres` 在 PATH 中 | `python packaging/desktop/build.py windows` |
| 在 macOS 上交叉构建 Windows x64 | `brew install mingw-w64 nsis cmake ninja` | `python3 packaging/desktop/build.py windows` |

在 Mac 上构建 DMG 前，先安装构建工具和图片格式依赖。打包脚本会从固定版本的源码编译 libvips，无需安装 Homebrew 的 `vips`。

```sh
brew install pkg-config cmake meson ninja dylibbundler glib jpeg-turbo libpng libtiff webp aom libexif little-cms2 highway librsvg
```

首次构建需要联网。脚本会构建 OpenCV 4.10.0，打包 Web 工作空间、人脸模型和媒体工具，后续构建可复用 `build/desktop-cache/`。安装包输出到 `build/`。macOS 应用默认使用本地 ad-hoc 签名，Windows 安装包默认未签名。

桌面版自带 Jellyfin FFmpeg、FFprobe 和 libvips，可离线生成 HEIC 缩略图和转码 HEVC 视频。安装时只需对应平台的安装包。构建还会生成媒体组件源码包和 SHA-256 校验文件。发布前请阅读[媒体组件与分发说明](packaging/desktop/README.md)。

## 参与贡献

欢迎在 [Issues](https://github.com/jerry-tao/fily/issues) 反馈问题或提出建议，也欢迎提交 Pull Request。报告问题时请附上操作系统、Fily 版本、复现步骤和预期结果。请隐去私人路径、文件名和密钥。

修改同步或恢复逻辑后，可运行 `go test ./pkg/synced ./e2e/...`。前端检查见 [Web 测试说明](web/README.md#检查)。

## 许可证

Fily 自有代码采用 [Apache License 2.0](LICENSE)。个人和企业都可以免费使用、修改和分发，也可以基于它开发商业产品。再分发时请附上许可证、保留适用的版权和 [NOTICE](NOTICE) 声明，并标明修改过的文件。

第三方组件和模型各自适用原许可证。人脸模型的许可见 [YuNet（MIT）](pkg/face/models/LICENSE-yunet) 和 [SFace（Apache-2.0）](pkg/face/models/LICENSE-sface)。桌面版随附的 Jellyfin FFmpeg 采用 GPL-3.0-or-later，libvips 采用 LGPL。重新打包或分发桌面版前，请阅读[第三方组件与分发说明](packaging/desktop/README.md)。
