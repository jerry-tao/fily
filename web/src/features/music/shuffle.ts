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
