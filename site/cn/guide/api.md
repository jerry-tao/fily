# HTTP / File API

Fily 内置 REST 风格的 HTTP / File API，支持 Bearer Token 认证与自动生成的 OpenAPI 文档，方便通过脚本、自动化工具或自建应用直接读写、检索和管理文件。

## 认证与权限（API Token）

- 在 Fily 中创建 API Token 后，请求时通过请求头携带：
  ```http
  Authorization: Bearer <TOKEN>
  ```
- Token 支持区分**读 / 写权限**，可设置过期时间（最长 `3650` 天），也可随时吊销。
- 安全保护：使用 API Token 访问存储桶接口时，响应会自动省略宿主机本地路径和备份目标信息。

## 内置接口文档

启动 Fily 后，可以直接在浏览器或工具中查看自动生成的接口文档：

| 路径 | 格式 |
| --- | --- |
| `/api/docs` | HTML 交互阅读文档 |
| `/api/docs.md` | Markdown 文档 |
| `/api/openapi.json` | OpenAPI 3 JSON 规范 |

## 常用接口一览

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
