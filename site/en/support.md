---
title: Support
description: Get help with Fily, Fily Premium purchases and restore, troubleshooting, and issue reporting.
---

# Fily Support

Thank you for using Fily. If you need help with Fily Server, Desktop, or Mobile apps (iOS / Android), please use the resources below.

## Contact & Issue Reporting

- **Support Email**: [fily.server.support@gmail.com](mailto:fily.server.support@gmail.com)
- **Bug Reports & Feature Requests**: Open an issue on [GitHub Issues](https://github.com/jerry-tao/fily/issues)
- **Documentation & Setup Guide**: [Quick Start](/en/guide/getting-started)
- **Frequently Asked Questions**: [FAQ](/en/guide/faq)
- **Source Code & Releases**: [https://github.com/jerry-tao/fily](https://github.com/jerry-tao/fily)

## Common Support Topics

### 1. Connecting to Your Self-Hosted Fily Server
- Make sure your phone and the computer running Fily Server are on the same local network, or connected via reverse proxy, Tailscale, or VPN.
- On iOS, check **Settings → Fily** and ensure **Local Network** permission is enabled for LAN server discovery and casting.
- If automatic LAN discovery does not find your server, enter your full server URL manually on the sign-in screen (for example `http://192.168.x.x:8080` or your HTTPS domain).

### 2. Fily Premium Purchases, Restore & Refunds
- **Lifetime Unlock**: Fily Premium is a one-time purchase with no recurring subscription, and includes a free trial option.
- **iOS (App Store)**:
  - Tied to your Apple Account. On a new device or reinstall, open **Settings → Fily Premium** and tap **Restore Purchases**.
  - Tap **Redeem Code** to redeem an Apple offer/promo code via the system sheet.
  - Refunds are handled directly by Apple at [reportaproblem.apple.com](https://reportaproblem.apple.com).
- **Android Direct APK (Creem License Key)**:
  - After checkout (or \$0 trial signup), open **Settings → Fily Premium**, tap **Enter License Key**, and paste the key from your receipt email.
  - When switching devices, tap **Deactivate Device** on your old device to free up an activation slot (up to 5 devices per Lifetime key).
  - For refunds within 14 days of purchase, email [fily.server.support@gmail.com](mailto:fily.server.support@gmail.com) with your purchase email or order ID (see [Terms & Refund Policy](/en/terms)).

### 3. Photo Backup & Offline Cache
- If photo backup cannot read your library, verify that full Photos access is granted under **Settings → Fily → Photos**.
- Offline cached videos and music are stored locally inside the app and can be removed at any time from the Offline screen to free up storage.

## Helpful Information for Bug Reports

When opening a GitHub issue, including the following details helps us resolve it faster:

1. **Device & OS Version** (e.g., iPhone 16 / iOS 18, Windows 11, macOS)
2. **Fily App Version** (shown at the bottom of the in-app Settings screen)
3. **Steps to Reproduce** and what you expected to happen
4. **Debug Logs (Optional)**: You can temporarily enable local debug logging in Settings and attach relevant snippets (please remove any private server URLs or tokens)

---

Related Links: [Privacy Policy](/en/privacy) · [GitHub Repository](https://github.com/jerry-tao/fily)
