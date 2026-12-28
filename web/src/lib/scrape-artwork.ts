export function scrapeArtworkPreview(src?: string) {
  const value = src?.trim();
  if (!value) return undefined;
  if (value.startsWith("/") && !value.startsWith("//") && !value.includes("\\")) return value;
  if (/^https?:\/\//i.test(value)) return `/api/media/scrape/artwork?url=${encodeURIComponent(value)}`;
  return undefined;
}
