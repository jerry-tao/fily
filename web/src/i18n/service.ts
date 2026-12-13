import messages from "./service-en.json";
import english from "./en.json";
import type { Locale } from "./translate";

// Older API endpoints return English codes or browser network errors.
const chinese = new Map(Object.entries({
  "invalid param": "参数无效",
  "invalid bucket name": "存储桶名称无效",
  "not found": "找不到请求的资源",
  "already exist": "已存在",
  "invalid value": "无效的值",
  "invalid group": "无效的分组",
  "invalid type": "无效的类型",
  "id is required": "缺少 ID",
  "invalid offset": "偏移量无效",
  "invalid limit": "数量限制无效",
  "invalid json": "JSON 格式无效",
  "location is not a dir": "指定路径不是目录",
  "tmp is not a dir": "临时文件路径不是目录",
  "missing backup location": "缺少备份目录",
  "missing backup source directory": "缺少备份源目录",
  "invalid output filename": "输出文件名无效",
  "invalid backup key: use fily sync key": "备份密钥无效，请使用 fily sync key 生成密钥",
  "invalid backup retention": "备份保留策略无效",
  "existing backup uses a different encryption mode": "已有备份使用了不同的加密方式",
  "file size or checksum does not match metadata": "文件大小或校验和与元数据不符",
  "invalid Fily v2 header or object type": "Fily v2 文件头或对象类型无效",
  "invalid v2 file metadata": "v2 文件元数据无效",
  "file metadata too large": "文件元数据过大",
  "cannot restore a directory as a file": "不能将目录恢复为文件",
  "unexpected trailing index data": "索引末尾有多余的数据",
  "backup index missing from populated v2 backup": "已有的 v2 备份缺少索引",
  "invalid ZIP path": "ZIP 文件路径无效",
  "permission denied": "没有访问权限",
  "file does not exist": "文件不存在",
  "Failed to fetch": "无法连接服务器，请检查网络后重试。",
  "Load failed": "网络请求失败，请重试。",
  "NetworkError when attempting to fetch resource.": "网络请求失败，请重试。",
}));

// Stored notifications and errors use Go format strings. Match only known
// complete messages. %w is a nested error, %s is data (e.g. a path or name).
const patterns = Object.entries(messages).filter(([source]) => source.includes("%")).map(([source, text]) => {
  const fields: string[] = [];
  const pattern = source.split(/(%(?:d|s|w|\.2f))/).map((part, i) => {
    if (i % 2 === 0) return part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    fields.push(part);
    if (part === "%d") return "(\\d+)";
    if (part === "%.2f") return "([\\d.]+)";
    return "([\\s\\S]+?)";
  }).join("");
  return { pattern: new RegExp("^" + pattern + "$"), text, fields };
});

type Format = (text: string, values: string[]) => string;

export function serviceMessage(value: string, locale: Locale, format: Format): string {
  if (locale === "zh-CN") return chinese.get(value) ?? value;
  if (Object.hasOwn(english, value)) return english[value as keyof typeof english];
  if (!value.includes("%") && Object.hasOwn(messages, value)) return messages[value as keyof typeof messages];
  if (!/[\u3400-\u9fff「]/.test(value)) return value;

  // The service appends a second sentence when some files were skipped.
  const suffix = value.match(/。(?= (?:有 )?\d+ (?:张图片无法|个候选文件)|文件失败 )/);
  if (suffix?.index !== undefined) {
    const split = suffix.index + 1;
    return serviceMessage(value.slice(0, split), locale, format) + " " +
      serviceMessage(value.slice(split), locale, format).trimStart();
  }

  for (const { pattern, text, fields } of patterns) {
    const match = pattern.exec(value);
    if (!match) continue;
    const values = match.slice(1).map((field, index) =>
      fields[index] === "%w" ? serviceMessage(field, locale, format) : field,
    );
    return format(text, values);
  }
  return value;
}
