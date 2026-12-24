import { Clock3, Database, FileClock, Film, FolderCog, Globe, KeyRound, KeySquare, Network, ScanFace } from "lucide-react";

const entries = [
  // 内容库来源与识别（顺序与左侧导航「照片 → 媒体 → 音乐」一致）
  {
    href: "/settings/sources",
    name: "照片来源",
    description: "选择照片库收录的存储桶。",
    icon: FolderCog,
  },
  {
    href: "/settings/faces",
    name: "人脸识别",
    description: "启用或暂停后台扫描，调整提醒张数和重试失败照片。",
    icon: ScanFace,
  },
  {
    href: "/settings/media",
    name: "媒体来源",
    description: "管理电影、剧集来源和扫描结果。",
    icon: FolderCog,
  },
  {
    href: "/settings/scraper",
    name: "影视刮削",
    description: "配置 TMDB API Key 与默认影视刮削语言。",
    icon: Film,
  },
  {
    href: "/settings/music",
    name: "音乐来源",
    description: "选择音乐库收录的存储桶，管理后台扫描。",
    icon: FolderCog,
  },

  // 后台任务与审计
  {
    href: "/settings/schedules",
    name: "任务调度",
    description: "设置文件索引、自动备份和重复文件检测的运行时间。",
    icon: Clock3,
  },
  {
    href: "/settings/audit",
    name: "文件审计日志",
    description: "查看上传、修改、删除和扫描记录，下载当前日志或归档。",
    icon: FileClock,
  },

  // 密钥与外部接口
  {
    href: "/settings/keys",
    name: "密钥管理",
    description: "管理所有存储桶共用的备份密钥。",
    icon: KeyRound,
  },
  {
    href: "/settings/tokens",
    name: "API 密钥",
    description: "为脚本和 MCP 客户端创建文件接口访问密钥。",
    icon: KeySquare,
  },
  {
    href: "/settings/s3",
    name: "S3 对象存储",
    description: "配置 S3 兼容接口端口、CORS 与 Access Key 密钥。",
    icon: Database,
  },

  // 网络与服务连接
  {
    href: "/settings/proxy",
    name: "网络代理",
    description: "配置对外请求使用的全局 HTTP / SOCKS5 代理。",
    icon: Globe,
  },
  {
    href: "/settings/listen",
    name: "监听地址",
    description: "设置工作空间和 WebDAV 共用的 IP 和端口。",
    icon: Network,
  },
] as const;

export const settingsMenu = entries.filter(
  ({ href }) => href !== "/settings/listen" || process.env.NEXT_PUBLIC_FILY_DESKTOP === "1",
);
