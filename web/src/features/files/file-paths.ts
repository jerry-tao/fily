export function virtualPath(bucket: string, path: string) {
  const parts = [bucket, ...path.split("/").filter(Boolean)];
  return "/" + parts.join("/");
}

export function joinDirectoryPath(directory: string, name: string) {
  const base = directory === "/" ? "" : directory.replace(/\/+$/, "");
  return `${base}/${name}`;
}

export function parentBucketPath(path: string) {
  const segments = path.split("/").filter(Boolean);
  if (segments.length <= 1) return "/";
  return "/" + segments.slice(0, -1).join("/");
}

const invalidNameChars = /[/\\:*?"<>|\u0000-\u001f\u007f]/;

export function validateEntryName(name: string): string | null {
  const trimmed = name.trim();
  if (!trimmed || trimmed === "." || trimmed === ".." || invalidNameChars.test(trimmed)) {
    return "请输入有效的文件或文件夹名称";
  }
  return null;
}
