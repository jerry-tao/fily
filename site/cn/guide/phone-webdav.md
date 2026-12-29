# 同步手机照片

直接使用 **Fily 移动端 App**（iOS / Android）即可把手机相册增量备份到家里的电脑，支持自动去重、断点续传，照片只在你的手机与电脑之间直连传输。

<div class="fily-doc-phone">
  <img src="/mobile/photos-zh.webp" alt="Fily 移动端照片库与相册同步界面" />
</div>

## 使用 Fily 移动端同步步骤

1. 先按[修改监听地址](/cn/guide/getting-started#修改监听地址)把 Fily 切换到这台电脑的局域网 IP（例如 `192.168.1.20`），确保手机在同一局域网内可以访问。
2. 在 iOS 或 Android 上安装 Fily 客户端（见[下载页](/cn/download)），并登录你的 Fily 服务器。
3. 在 App 首页进入 **「相册备份」**，选择目标存储桶（例如 `Photos`）以及需要同步的手机相册，开启增量备份。
4. 在 **「设置 → 照片来源」** 中确认已勾选 `Photos`，同步后的照片会自动按日期、城市和人物归类展示。
5. 如果该存储桶绑定了备份目的地，Fily 会按计划自动把新同步的手机照片再多存一份到第二块硬盘或加密网盘。

::: tip 免费版与 Fily Premium
在 Fily 移动端手动上传照片与浏览整个照片库均免费提供；自动增量相册备份属于 [Fily Premium](/cn/pricing) 功能（一次买断，支持免费试用）。
:::

## 或使用其他支持 WebDAV / S3 的软件

你也可以选择使用其他支持 WebDAV 或 S3 协议的第三方手机备份与同步工具连接 Fily，具体连接参数与配置示例请查看 [WebDAV 与 S3](/cn/guide/webdav-and-s3)。
