# 桌面版第三方组件与分发说明

按[贡献指南中的构建说明](../../CONTRIBUTING.md#构建桌面安装包)生成离线安装包。首次构建会下载依赖并校验固定归档的 SHA-256，缓存目录为 `build/desktop-cache/`。最终用户无需安装 Homebrew、FFmpeg 或 libvips。

Fily 自有代码采用 [Apache-2.0](../../LICENSE)。桌面版将 [LICENSE](../../LICENSE) 和 [NOTICE](../../NOTICE) 放在 macOS 的 `Fily.app/Contents/Resources/` 或 Windows 安装目录下。下文的 `media/` 路径均相对于这个目录。各第三方组件保留自己的许可。

## 安装包包含什么

| 用途 | 来源 | 构建方式 |
| --- | --- | --- |
| 视频、音频和元数据 | [Jellyfin FFmpeg 8.1.3-2](https://github.com/jellyfin/jellyfin-ffmpeg/releases/tag/v8.1.3-2) | `ffmpeg` 和 `ffprobe` 使用同一份官方 portable GPL 构建。macOS 与 Windows 随包分发；Linux 便携包不包含 FFmpeg，由 [install.sh](../linux/install.sh) 或 [Dockerfile](../../Dockerfile) 直接从上游校验下载。 |
| 图片处理 | [libvips 8.18.0](https://github.com/libvips/libvips/releases/tag/v8.18.0) | macOS 和 Linux 从源码构建共享库和 CLI，Windows 使用官方 `web` 动态库包。 |
| HEIC 和 AVIF | [libheif 1.20.2](https://github.com/strukturag/libheif/releases/tag/v1.20.2) 和 [libde265 1.1.3](https://github.com/strukturag/libde265/releases/tag/v1.1.3) | 三个平台都从固定版本源码构建，启用 HEVC 解码和 AV1 编解码，关闭 x265、Kvazaar 和外部插件加载。 |
| DNG / RAW 兜底解码 | [LibRaw 0.22.3](https://github.com/LibRaw/LibRaw/releases/tag/0.22.3)（`dcraw_emu`） | 三个平台仅从核心源码构建独立 `dcraw_emu`（LGPL-2.1 / CDDL-1.0），不引入 GPL demosaic 扩展包；优先读取内嵌预览图，仅在缺失可用内嵌预览时调用。 |
| 人脸识别 | GoCV、OpenCV 4.10.0、YuNet 和 SFace | [OpenCV 构建选项](opencv.cmake)关闭了 FFmpeg，模型和各自的许可嵌入应用。 |

**只有照片处理这条路径限制了 HEVC 编码。** 视频工具使用上游完整 GPL 构建，包含 x265。Fily 通过独立进程调用 FFmpeg 和 FFprobe。桌面启动器会将随包工具目录放在 PATH 前面。

## libvips 的依赖范围

- **macOS** 的 [Meson 配置](vips_sdk.py)关闭自动发现可选功能和外部模块，明确关闭 FFTW、Poppler 和 libimagequant。构建时会检查 Fily 和 `vips` 的链接路径，两者都需要指向本次编译的库。无需卸载本机已有的 libvips。
- **Windows x64** 使用 [vips-dev-w64-web-8.18.0.zip](https://github.com/libvips/build-win64-mxe/releases/tag/v8.18.0)。它省去了完整版的 FFTW 和 Poppler，保留 `libimagequant.dll`。[该版本的依赖清单](https://github.com/libvips/build-win64-mxe/blob/v8.18.0/README.md)注明它是 BSD-2-Clause 的 2.4.1 分支，版权声明见 [NOTICE](../../NOTICE)。打包时会校验归档摘要和 `versions.json`。

两个平台均保留 JPEG、PNG、GIF、TIFF、WebP、HEIC 和 AVIF 的读取能力。精简构建不提供 Poppler 的 PDF 转图功能，也不保证支持此前由 ImageMagick 等可选模块读取的格式。

## 构建与验证

构建脚本在 `build/` 生成带版本、Git 短提交号和目标架构的安装包、配套的 `*-media-sources.zip`，并为两者分别写入 `.sha256`。校验文件中的路径相对于产物所在目录。

GitHub Actions 会在原生构建时加上 `--test`，运行命令行、桌面监听地址切换、文件监听和备份测试。在 Mac 上用 `python3 packaging/desktop/build.py macos --test`，在 Windows 上用 `python packaging/desktop/build.py windows --test` 即可复现。macOS 测试直接使用打包时编译的 libvips。交叉构建 Windows 安装包时请省略 `--test`。

在目标系统上构建时，[verify_media.py](verify_media.py) 会检查许可文件、工具版本、图片加载器和随包依赖。测试会从 HEIC 照片生成 JPEG 缩略图，读写 PNG、TIFF、WebP 和 AVIF，再将 HEVC 实况照片视频转为 H.264/AAC 并用 FFprobe 检查结果。[verify_face.py](verify_face.py) 还会验证人脸识别和 HEIC 读取。交叉构建 Windows 安装包时只能做静态检查。GitHub Actions 在对应系统安装或复制应用后再次运行测试。

已安装的应用也可以从仓库根目录单独验证。将路径替换为实际安装位置。

**macOS**

```sh
python3 packaging/desktop/verify_media.py /Applications/Fily.app/Contents/MacOS/Fily
```

**Windows PowerShell**

```powershell
python packaging/desktop/verify_media.py "$env:LOCALAPPDATA\Programs\Fily\Fily.exe"
```

## 发布桌面版

手动运行时不勾选 **Create a draft release**，只会生成开发版。安装包文件名、侧栏和 `--version` 都会显示类似 `0.1.0-dev.12+abcd1234` 的版本号。`12` 是 Desktop installers 工作流的运行编号，重新运行同一次任务时保持不变。`abcd1234` 是提交号前八位。开发版不会创建标签或改变已发布的版本。macOS 的系统版本字段保留纯数字版本号。

1. 在 [pkg/pkg.go](../../pkg/pkg.go) 的 `Version` 中填写版本号，例如 `0.1.0`。把需要发布的提交推送到 `main`。
2. 打开 [Desktop installers](https://github.com/jerry-tao/fily/actions/workflows/desktop.yml) → **Run workflow**，选择 `main`，勾选 **Create a draft release from the default branch**。也可以直接推送对应的版本标签（如 `v0.1.0`）触发同一流程。两种方式都使用 `Version` 原值构建，选一种即可。
3. 等待 Windows x64、macOS Apple 芯片版和 Linux x64 便携包（含多发行版容器与 Docker 冒烟测试）全部通过。工作流会检查应用内的版本号和提交号，核对产物及媒体源码包的 SHA-256，再创建 [Release 草稿](https://github.com/jerry-tao/fily/releases)。上传后会逐一比对 GitHub 返回的七个附件的名称与 SHA-256。推送版本标签时，还会自动将 Linux 镜像发布到 GHCR。只有处理草稿的任务使用 GitHub 自动提供的 `contents: write` 权限。
4. 等到工作流成功，从运行摘要打开草稿。完成[分发前检查](#分发前检查)，确认版本、提交、三个平台产物、三个媒体源码包和 `SHA256SUMS`，按需补充更新说明。选中 **Set as the latest release**，点击 **Publish release**。发布前从草稿的附件列表取包测试。正文中的版本下载链接和 README 的最新版链接在发布后生效。私有仓库的下载需要登录并有读取权限。

普通推送到 `main` 只运行日常检查。手动创建草稿时，如果构建期间 `main` 已更新，请从最新提交重新运行。工作流不会覆盖已有版本。若上传中断或校验失败，请先核对并处理同版本的未发布草稿，再重试。

发布后请保留 `Fily-Windows-x64-Setup.exe`、`Fily-macOS-arm64.dmg` 和 `Fily-Linux-x64.tar.gz` 三个固定文件名，方便 README 和安装脚本始终链接到最新版。旧版本保存在各自的 Release 下。如需重试构建，在 Actions 中重跑失败的任务。已发布的版本请使用新版本号更新。

## 分发前检查

- `media/FFmpeg.README` 记录上游地址、归档校验值和编译参数。`FFmpeg.LICENSE` 和 `FFmpeg.LICENSE.md` 来自对应源码版本。libvips 的许可文件在 macOS 为 `media/libvips.LICENSE`，Windows 为 `media/LICENSE`。`media/licenses/` 包含 Go 模块、OpenCV、模型、libheif、libde265 和 LibRaw 的许可材料。
- 配套 ZIP 包含 Fily 打包脚本、Jellyfin FFmpeg 及其 `builder/`、libvips、LibRaw 和本次构建的 HEIF 组件源码。**它只包含部分依赖源码**。公开分发前还需核对上游打包补丁、FFmpeg 静态依赖、libvips 的运行库、Web 前端及其他第三方声明，补齐对应源码和构建材料，确认用户可以获取。参阅 [GPLv3 第 6 条](https://www.gnu.org/licenses/gpl-3.0.html#section6) 和 [FFmpeg 的许可说明](https://ffmpeg.org/legal.html)。
- 发布前单独评估目标市场、分发主体和使用方式涉及的 HEVC 等专利授权。使用上游预编译包或通过上述测试都不能证明已获得专利许可。

## 更新依赖

更新 [media.py](media.py) 中的版本、各架构的发布文件名和 SHA-256，核对源码归档与上游标签一致。升级 libvips 时检查 Windows 包的目录名、`versions.json` 和上游依赖许可，并复核 [heif.py](heif.py) 的导入库与头文件版本。随后重新构建全部目标，在对应系统上验证安装包。
