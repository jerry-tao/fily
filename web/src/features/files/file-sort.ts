export type FileSortKey = "name" | "size" | "modTime";
export type FileSortDirection = "asc" | "desc";
export type FileSort = {
  key: FileSortKey;
  direction: FileSortDirection;
};

export type SortableFileEntry = {
  id: number;
  name: string;
  path: string;
  isDir: boolean;
  size: number;
  modTime: string;
};

export const defaultFileSort: FileSort = {
  key: "name",
  direction: "asc",
};

export function defaultDirectionForSortKey(key: FileSortKey): FileSortDirection {
  return key === "name" ? "asc" : "desc";
}

export function toggleFileSort(current: FileSort, key: FileSortKey): FileSort {
  if (current.key === key) {
    return { key, direction: current.direction === "asc" ? "desc" : "asc" };
  }
  return { key, direction: defaultDirectionForSortKey(key) };
}

const collators = new Map<string, Intl.Collator>();

function getNaturalCollator(locale?: string): Intl.Collator {
  const key = locale || "";
  let collator = collators.get(key);
  if (!collator) {
    collator = new Intl.Collator(locale || undefined, {
      numeric: true,
      sensitivity: "base",
    });
    collators.set(key, collator);
  }
  return collator;
}

export function compareNaturalName(a: string, b: string, locale?: string): number {
  const cmp = getNaturalCollator(locale).compare(a, b);
  if (cmp !== 0) return cmp;
  if (a < b) return -1;
  if (a > b) return 1;
  return 0;
}

function parseTimestamp(value: string): number {
  const ms = Date.parse(value);
  return Number.isNaN(ms) ? 0 : ms;
}

function compareFallback(a: SortableFileEntry, b: SortableFileEntry, locale?: string): number {
  const nameCmp = compareNaturalName(a.name, b.name, locale);
  if (nameCmp !== 0) return nameCmp;
  if (a.path < b.path) return -1;
  if (a.path > b.path) return 1;
  return a.id - b.id;
}

export function sortFileEntries<T extends SortableFileEntry>(
  entries: readonly T[],
  sort: FileSort,
  locale?: string,
): T[] {
  const sign = sort.direction === "asc" ? 1 : -1;
  return [...entries].sort((a, b) => {
    if (sort.key === "name") {
      // Keep folders grouped ahead of files when browsing by name.
      if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
      const cmp = compareNaturalName(a.name, b.name, locale);
      if (cmp !== 0) return cmp * sign;
      if (a.path < b.path) return -1 * sign;
      if (a.path > b.path) return 1 * sign;
      return (a.id - b.id) * sign;
    }

    if (sort.key === "size") {
      // Folders participate directly alongside files using their recursive size.
      const diff = a.size - b.size;
      if (diff !== 0) return diff * sign;
      return compareFallback(a, b, locale);
    }

    const timeDiff = parseTimestamp(a.modTime) - parseTimestamp(b.modTime);
    if (timeDiff !== 0) return timeDiff * sign;
    return compareFallback(a, b, locale);
  });
}
