export function shuffleTracks<T>(
  tracks: readonly T[],
  random: () => number = Math.random,
): T[] {
  const copy = [...tracks];
  for (let i = copy.length - 1; i > 0; i--) {
    const j = Math.floor(random() * (i + 1));
    [copy[i], copy[j]] = [copy[j], copy[i]];
  }
  return copy;
}

export function shuffleFromCurrent<T>(
  items: readonly T[],
  currentIndex: number,
  random: () => number = Math.random,
): T[] {
  if (items.length <= 1) return [...items];
  if (currentIndex < 0 || currentIndex >= items.length) {
    return shuffleTracks(items, random);
  }
  const current = items[currentIndex];
  const rest = items.filter((_, i) => i !== currentIndex);
  return [current, ...shuffleTracks(rest, random)];
}
