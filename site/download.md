# 下载 Fily

<VersionBadge locale="zh" />

选择对应平台的最新稳定版安装包。其他版本和 `SHA256SUMS` 校验文件见 [GitHub Releases](https://github.com/jerry-tao/fily/releases)。

<QuickDownload locale="zh" />

::: tip 首次运行提示
Windows 安装包尚未签名，macOS 应用未经 Apple 公证，系统可能会提示无法验证开发者。只需下载对应平台的一个文件即可安装。
:::

## Linux 与 Docker 部署

### 方式一：安装脚本（推荐）

自动识别架构、下载并校验最新 Linux 便携包，并直接从上游 Jellyfin FFmpeg 拉取 `ffmpeg` 和 `ffprobe`：

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash
```

如需同时注册并启动 `systemd` 服务，可传 `--systemd`：

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash -s -- --systemd --listen 0.0.0.0:8000
```

### 方式二：Docker 快速启动

```sh
docker run -d --name fily \
  -p 8000:8000 \
  -v ./fily-data:/data \
  -v /mnt/photos:/mnt/photos \
  ghcr.io/jerry-tao/fily:latest
```

启动后在浏览器打开 `http://127.0.0.1:8000/` 创建管理员账户。
