export type SourceChanges = Map<number, { enabled: boolean; error?: string }>;
export type SetSource = (id: number, enabled: boolean) => Promise<unknown>;

// Polling can change saved selections or make a bucket unavailable during editing.
export function pendingSourceChanges(
  rows: { id: number; current: boolean; disabled?: boolean }[],
  draft: SourceChanges,
) {
  const changes: SourceChanges = new Map();
  for (const { id, current, disabled } of rows) {
    const edit = draft.get(id);
    if (edit && !disabled && edit.enabled !== current) changes.set(id, edit);
  }
  return changes;
}

// Each source is saved independently. Keep only failed edits for the next attempt.
export async function saveSourceChanges(changes: SourceChanges, setSource: SetSource) {
  const failed: SourceChanges = new Map();
  for (const [id, { enabled }] of changes) {
    try {
      await setSource(id, enabled);
    } catch (error) {
      failed.set(id, { enabled, error: error instanceof Error ? error.message : String(error) });
    }
  }
  return failed;
}
