# 参与贡献 · Contributing to Fily

[简体中文](#开发与构建) · [English](#development-and-builds)

## 开发与构建

```sh
git clone https://github.com/jerry-tao/fily.git
cd fily
```

### 运行独立服务

准备 Go 1.23+ 和 Node.js 22.13+。在 macOS 或 Linux 上先安装 libvips 开发库，然后在仓库根目录启动 Go 服务。

```sh
go run ./cmd/server --path="$HOME/.fily"
```

独立服务默认在 `127.0.0.1:8000` 提供 API 和 WebDAV。服务会自动创建数据目录，省略 `--path` 时使用当前工作目录。在另一个终端从仓库根目录启动前端。

```sh
cd web
npm ci
npm run dev
```

打开[本机工作空间](http://127.0.0.1:3000)创建管理员账户。媒体工具路径等设置见 [Web 工作空间指南](web/README.md#本地启动)。桌面安装包已包含前端和后端。

### 构建桌面安装包

打开 GitHub Actions 的 [Desktop installers](https://github.com/jerry-tao/fily/actions/workflows/desktop.yml)，选择 **Run workflow**。默认生成开发版（如 `0.1.0-dev.12+abcd1234`），完成后在 **Artifacts** 下载并解压 `Fily-macos` 或 `Fily-windows`。维护者可以勾选 **Create a draft release**，按 `pkg.Version` 构建正式版并生成[发布草稿](packaging/desktop/README.md#发布桌面版)。

本地构建需要 Go 1.23+、Node.js 22.13+、Python 3.9+。从仓库根目录运行对应命令。

| 构建目标 | 额外依赖 | 命令 |
| --- | --- | --- |
| macOS，当前 CPU 架构 | Xcode 命令行工具和下方 Homebrew 依赖 | `python3 packaging/desktop/build.py macos` |
| Windows x64 | curl、CMake、Ninja、NSIS 3、64 位 MinGW-w64，确保 `gcc`、`g++`、`windres` 在 PATH 中 | `python packaging/desktop/build.py windows` |
| 在 macOS 上交叉构建 Windows x64 | `brew install mingw-w64 nsis cmake ninja` | `python3 packaging/desktop/build.py windows` |
| Linux（便携 `.tar.gz`，当前架构） | `build-essential pkg-config cmake meson ninja-build patchelf curl xz-utils` 及下方 `libvips` 开发库（推荐在 Ubuntu 22.04 容器中构建以兼顾旧版 glibc） | `python3 packaging/desktop/build.py linux` |
| Docker 镜像 | Docker BuildKit | `docker build -t fily .` |

在 Mac 上构建 DMG 前，先安装构建工具和图片格式依赖。打包脚本会从固定版本的源码编译 libvips，无需安装 Homebrew 的 `vips`。

```sh
brew install pkg-config cmake meson ninja dylibbundler glib jpeg-turbo libpng libtiff webp aom libexif little-cms2 highway librsvg
```

首次构建需要联网。脚本会构建 OpenCV 4.10.0，打包 Web 工作空间、人脸模型和媒体工具，后续构建可复用 `build/desktop-cache/`。安装包输出到 `build/`。macOS 应用默认使用本地 ad-hoc 签名，Windows 安装包默认未签名。

桌面版自带 Jellyfin FFmpeg、FFprobe 和 libvips，可离线生成 HEIC 缩略图和转码 HEVC 视频。安装时只需对应平台的安装包。构建还会生成媒体组件源码包和 SHA-256 校验文件。发布前请阅读[媒体组件与分发说明](packaging/desktop/README.md)。

### 测试

修改同步或恢复逻辑后，可运行 `go test ./pkg/synced ./e2e/...`。前端检查见 [Web 测试说明](web/README.md#检查)。

## Development and builds

```sh
git clone https://github.com/jerry-tao/fily.git
cd fily
```

### Run the standalone server

Install Go 1.23+ and Node.js 22.13+. On macOS or Linux, install the libvips development libraries. Start the Go service from the repository root.

```sh
go run ./cmd/server --path="$HOME/.fily"
```

The standalone server provides the API and WebDAV at `127.0.0.1:8000` by default. It creates the data directory automatically. Omitting `--path` uses the current working directory. Start the frontend in another terminal from the repository root.

```sh
cd web
npm ci
npm run dev
```

Open the [local workspace](http://127.0.0.1:3000) to create your administrator account. See the [workspace guide](web/README.md#本地启动) for media tool paths. The desktop installer includes both the frontend and backend.

### Build desktop installers

In GitHub Actions, open [Desktop installers](https://github.com/jerry-tao/fily/actions/workflows/desktop.yml) and select **Run workflow**. The default build gets a development version such as `0.1.0-dev.12+abcd1234`. Download and extract `Fily-macos` or `Fily-windows` from **Artifacts**. Maintainers can select **Create a draft release** to build with `pkg.Version` and prepare a [release draft](packaging/desktop/README.md#发布桌面版).

Local builds require Go 1.23+, Node.js 22.13+, and Python 3.9+. Run the command for your target from the repository root.

| Target | Additional dependencies | Command |
| --- | --- | --- |
| macOS, current CPU architecture | Xcode Command Line Tools and the Homebrew packages below | `python3 packaging/desktop/build.py macos` |
| Windows x64 | curl, CMake, Ninja, NSIS 3, and 64-bit MinGW-w64 with `gcc`, `g++`, and `windres` on PATH | `python packaging/desktop/build.py windows` |
| Windows x64 from macOS | `brew install mingw-w64 nsis cmake ninja` | `python3 packaging/desktop/build.py windows` |
| Linux (portable `.tar.gz`, current architecture) | `build-essential pkg-config cmake meson ninja-build patchelf curl xz-utils` and libvips dev headers (build in an Ubuntu 22.04 container for broad glibc compatibility) | `python3 packaging/desktop/build.py linux` |
| Docker image | Docker BuildKit | `docker build -t fily .` |

Before building a DMG, install the build tools and image format dependencies on your Mac. The build script compiles libvips from a pinned source release, so you can skip installing the Homebrew `vips` package.

```sh
brew install pkg-config cmake meson ninja dylibbundler glib jpeg-turbo libpng libtiff webp aom libexif little-cms2 highway librsvg
```

The first build needs internet access. It builds OpenCV 4.10.0 and bundles the web workspace, face models, and media tools. Later builds reuse `build/desktop-cache/`. Installers appear in `build/`. By default, the macOS app is ad hoc signed and the Windows installer is unsigned.

The desktop app includes Jellyfin FFmpeg, FFprobe, and libvips for offline HEIC thumbnails and HEVC transcoding. Users only need the installer. Builds also produce a media component source archive and SHA-256 checksums. Read the [media distribution notes](packaging/desktop/README.md) before publishing.

### Tests

After changing sync or restore logic, run `go test ./pkg/synced ./e2e/...`. See the [frontend checks](web/README.md#检查) for web changes.
