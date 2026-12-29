# 常见问题与许可

## 目录与迁移

- **原盘位置变动 / 更换电脑**：迁移源目录时请务必把根目录下的 `.fily-bucket-id` 一并移动。新环境核对标记匹配后，Fily 会继续索引与同步。
- **卸载或删除存储桶安全吗？** 安全。移除存储桶只会清除索引，原文件保留在磁盘上；移除备份地址也会保留已有副本。
- **有哪些文件不会被索引/同步？** 源目录中的隐藏文件和隐藏目录、符号链接及其他特殊文件会被跳过。备份目录中的 `.sync/` 用于保存索引信息，请保留。
- **如何查看版本号？** 侧栏「Fily 服务」旁显示版本号，鼠标悬停可查看完整提交号。

## 数据备份建议

更改安装位置不会移动应用数据。要完整备份 Fily 本身的账户、索引、设置、人物识别结果和任务历史，请一并备份数据目录中的：

- `fily.db`
- `settings.db`

默认位置见[安装与部署详解](/cn/guide/installation#应用数据目录)。

## 忘记加密密钥怎么办？

::: danger 无法找回
加密备份使用你保存的全局密钥进行本地加密。如果丢失了创建该备份时的原密钥，即使在 Fily 中重新生成新密钥，也**无法解密旧备份**。请务必把密钥和备份存放在不同的地方。
:::

## 移动端播放与 HDR / 杜比视界兼容性

- **Fily 移动端是否支持播放 HDR / Dolby Vision（杜比视界）视频？**
  Fily Premium 支持直接调用设备操作系统自带的原生播放引擎与硬件解码能力，本身不内置第三方杜比解码器，具体支持范围取决于您的设备硬件与操作系统：
  - **iOS / iPadOS**：通过系统原生 `AVPlayer` 播放，在支持 HDR / EDR 的机型上可原生输出 HDR10、HLG 以及苹果系统原生兼容的单层 Dolby Vision（Profile 5 / Profile 8），并支持多声道空间音频、画中画（PiP）与 AirPlay 投屏；对于苹果系统暂不支持的蓝光双层 Profile 7 片源，将自动无损播放其自带的 HDR10 基层。
  - **Android**：具体取决于设备硬件、系统 ROM 及芯片解码支持，不支持的格式会自动回退至内置播放器（`libmpv`）播放。
  - **Web 端**：原生高动态范围与无损 Remux 播放仅在移动端提供，Web 端保持标准兼容播放逻辑。

> **商标声明**：Dolby、Dolby Vision 及 Dolby Atmos 均为 Dolby Laboratories 的注册商标。Fily 为独立软件产品，与 Dolby Laboratories 无任何隶属或官方认证关系。

## 反馈问题

欢迎前往 [GitHub Issues](https://github.com/jerry-tao/fily/issues) 提交建议或反馈问题。提问时请附上：

1. 操作系统与部署方式（Windows / macOS / Linux / Docker）；
2. Fily 版本号；
3. 复现步骤和预期结果；
4. **请注意隐去私人路径、文件名和密钥。**

## 许可证

- Fily 自有代码采用 [Apache License 2.0](https://github.com/jerry-tao/fily/blob/main/LICENSE)。个人和企业都可以免费使用、修改和分发，也可以基于它开发商业产品。再分发时请附上许可证、保留版权和 [NOTICE](https://github.com/jerry-tao/fily/blob/main/NOTICE) 声明，并标明修改过的文件。
- 第三方组件和模型各自适用原许可证：
  - 人脸模型：[YuNet（MIT）](https://github.com/jerry-tao/fily/blob/main/pkg/face/models/LICENSE-yunet)、[SFace（Apache-2.0）](https://github.com/jerry-tao/fily/blob/main/pkg/face/models/LICENSE-sface)
  - 媒体组件：Jellyfin FFmpeg（GPL-3.0-or-later）、libvips（LGPL）、libheif / libde265、LibRaw（`dcraw_emu`）
  - 重新打包或分发桌面版前，请参阅仓库中的[第三方组件与分发说明](https://github.com/jerry-tao/fily/blob/main/packaging/desktop/README.md)。
