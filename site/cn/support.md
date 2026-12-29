---
title: 技术支持
description: Fily 使用帮助、Fily Premium 购买恢复、常见问题与问题反馈入口。
---

# Fily 技术支持

欢迎使用 Fily。如果您在使用 Fily 服务端、桌面端或移动端（iOS / Android）时遇到任何问题，可以通过以下方式获取帮助。

## 联系与问题反馈

- **支持邮箱**：[fily.server.support@gmail.com](mailto:fily.server.support@gmail.com)
- **问题反馈与功能建议**：前往 [GitHub Issues](https://github.com/jerry-tao/fily/issues) 提交新 Issue
- **快速开始与部署文档**：[使用指南](/cn/guide/getting-started)
- **常见问题解答**：[FAQ](/cn/guide/faq)
- **开源代码与版本发布**：[https://github.com/jerry-tao/fily](https://github.com/jerry-tao/fily)

## 常见支持主题

### 1. 无法连接或发现私有 Fily 服务器
- 请确认手机与运行 Fily 服务端的电脑位于同一局域网，或已通过反向代理 / Tailscale / VPN 连通。
- 在 iOS 系统 **设置 → Fily** 中，确认已开启 **本地网络** 权限，否则局域网自动发现与投屏功能将无法使用。
- 如果局域网自动扫描未列出服务器，可在登录页直接手动输入完整的服务器地址（如 `http://192.168.x.x:8080` 或您的 HTTPS 域名）。

### 2. Fily Premium 购买、恢复与退款
- **一次性买断权益**：Fily Premium 为一次性买断项目，无自动续费订阅，支持先免费试用再决定是否买断。
- **iOS（App Store）**：
  - 权益绑定您的 Apple Account；换机或重装后，进入 **设置 → Fily Premium** 点击 **恢复购买** 即可同步。
  - 兑换码在 **设置 → Fily Premium** 点击 **使用兑换码**，通过 Apple 官方界面核销。
  - 退款由 Apple 统一处理，请访问 [reportaproblem.apple.com](https://reportaproblem.apple.com)。
- **Android 自发包（Creem 激活码）**：
  - 付款或 0 元领取试用后，请在 **设置 → Fily Premium** 点击 **输入激活码** 粘贴收据邮件中的 License Key 即可激活。
  - 换机时可在旧设备的 **设置 → Fily Premium** 点击 **解绑当前设备** 释放激活名额（单个永久码支持最多 5 台设备）。
  - 购买 14 天内如需退款，请携带购买邮箱或订单号联系 [fily.server.support@gmail.com](mailto:fily.server.support@gmail.com)（详见 [服务条款与退款政策](/cn/terms)）。

### 3. 相册备份与离线缓存
- 如无法选择或备份手机照片，请在系统 **设置 → Fily → 照片** 中授予完整照片访问权限。
- 离线缓存的视频与音乐存储在应用本地空间中，可在 App 内的离线管理页面随时清理释放空间。

## 提交 Bug 时建议附带的信息

为了帮助我们更快定位问题，在提交 Issue 时建议一并提供：

1. **设备与系统版本**（例如 iPhone 16 / iOS 18、Windows 11、macOS 等）
2. **Fily 版本号**（可在客户端「设置」页底部查看）
3. **问题现象与复现步骤**
4. **本地调试日志（可选）**：如问题稳定复现，可在 App 设置中临时开启调试日志并导出相关片段（注意移除个人敏感地址或凭证）

---

相关链接：[隐私政策](/cn/privacy) · [GitHub 仓库](https://github.com/jerry-tao/fily)
