# API、WebDAV 与 S3 协议

除了 Web 工作空间，Fily 还内置了三种开放协议，方便你通过脚本、第三方客户端、备份工具或自建应用直接访问存储桶：

- **HTTP / File API**：Bearer Token 认证，内置自动生成的 OpenAPI 文档
- **WebDAV**：挂载在 `/webdav/`，使用账户 Basic 认证
- **S3 兼容协议**：独立监听端口，支持动态 AWS SigV4 认证与 CORS

## HTTP / File API

### 认证与权限（API Token）

- 在 Fily 中创建 API Token 后，请求时通过请求头携带：
  ```http
  Authorization: Bearer <TOKEN>
  ```
- Token 支持区分**读 / 写权限**，可设置过期时间（最长 `3650` 天），也可随时吊销。
- 安全保护：使用 API Token 访问存储桶接口时，响应会自动省略宿主机本地路径和备份目标信息。

### 内置接口文档

启动 Fily 后，可以直接在浏览器或工具中查看自动生成的接口文档：

| 路径 | 格式 |
| --- | --- |
| `/api/docs` | HTML 交互阅读文档 |
| `/api/docs.md` | Markdown 文档 |
| `/api/openapi.json` | OpenAPI 3 JSON 规范 |

### 常用接口一览

| 分类 | 方法与路径 | 说明 |
| --- | --- | --- |
| 存储桶 | `GET /api/buckets` | 列出所有存储桶 |
| 存储桶 | `GET /api/buckets/{id}` | 获取指定存储桶详情 |
| 文件浏览 | `GET /api/buckets/{id}/file` | 查询文件元数据或列出目录子项 |
| 文件浏览 | `GET /api/files/{id}` | 获取文件详情 |
| 文件传输 | `GET /file/{bucket}/{path}` | 下载或读取文件 |
| 文件传输 | `POST /file/` | 上传文件（同名冲突返回 HTTP `409`，传 `overwrite=1` 覆盖） |
| 文件管理 | `DELETE /file/{bucket}/{path}` | 删除文件或目录 |
| 搜索与事件 | `GET /api/search`、`GET /api/search/files` | 检索已索引条目 |
| 搜索与事件 | `GET /api/events` | 订阅文件变更事件 |

示例：

```sh
curl -H "Authorization: Bearer <TOKEN>" "http://127.0.0.1:8000/api/buckets"
```

## WebDAV

- **服务地址**：`http://主机:端口/webdav/`（与工作空间共用监听地址）
- **认证方式**：**Basic（基本认证）**，用户名和密码与 Fily 登录账户相同。
- **路径格式**：
  - 所有存储桶：`/webdav/`
  - 指定存储桶：`/webdav/Photos/`
  - 指定子目录：`/webdav/Photos/Phone/`
- **实现特性**：
  - 支持 `MKCOL`、`PUT`（流式暂存，写入中断可被正确记录）、`COPY` 和 `MOVE`（同服务内支持暂存提交与锁校验）。
  - 通过 WebDAV 修改或删除文件会直接作用在磁盘原件上。
- 手机照片自动同步步骤见[同步手机照片](/guide/phone-webdav)。

## S3 兼容协议

Fily 内置了基于 `gofakes3` 封装的 S3 兼容服务，适合搭配 `rclone`、Backup 工具、各类 S3 SDK 或前端应用使用。

### 启用与配置

在设置中启用 **S3** 服务并配置：

| 配置项 | 说明 |
| --- | --- |
| `enabled` | 开启或关闭 S3 服务 |
| `listen_addr` | S3 独立监听地址与端口（例如 `127.0.0.1:9000` 或 `0.0.0.0:9000`） |
| `cors_origins` | 允许的 CORS 来源，默认 `*`，也可填写逗号分隔的域名列表 |

### 认证与凭据

- 使用动态 **AWS Signature V4（SigV4）** 认证。
- 可在账户下独立创建、查看和吊销 **S3 凭据（Access Key / Secret Key）**，支持读写权限控制。

### 支持特性与限制

- 支持常规对象读写、列举及 **Multipart Upload（分片上传）**。
- 开启上传完整性校验；**每天 `00:00` 自动清理超过 24 小时**的过期未完成分片。
- 关闭对象版本控制（Versioning）。
- 浏览器可直接跨域访问（允许 `GET`、`HEAD`、`PUT`、`POST`、`DELETE`、`OPTIONS`）。
- 操作记录同样会写入文件审计日志（若已开启）。
