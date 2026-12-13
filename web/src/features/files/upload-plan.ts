// Limit overwrite permission to the names the user actually saw in the
// directory. New files in the same batch must still be created exclusively.
export function planUpload(
  files: { name: string }[],
  entries: { name: string; isDir: boolean }[],
): { duplicate: string } | { overwrite: Set<string> } {
  const present = new Set(entries.filter((entry) => !entry.isDir).map((entry) => entry.name));
  const seen = new Set<string>();
  const overwrite = new Set<string>();
  for (const { name } of files) {
    if (seen.has(name)) return { duplicate: name };
    seen.add(name);
    if (present.has(name)) overwrite.add(name);
  }
  return { overwrite };
}
