import type { Edit } from './edit.js';
import { conflict } from './errors.js';
import type { Plan } from './plan.js';
import type { Track } from './release.js';

// Play documents "qa" but some apps expose "internal". Never switch a
// form factor or redirect a custom track, and always prefer an exact ID.
export function alternateTrack(track: string) {
  const parts = /^(.*:|)(internal|qa)$/.exec(track);
  return parts ? parts[1] + (parts[2] === 'qa' ? 'internal' : 'qa') : undefined;
}

export function selectTrack(requested: string, tracks: Track[]) {
  const other = alternateTrack(requested);
  if (!other || tracks.some((t) => t.track === requested)) return requested;
  return tracks.some((t) => t.track === other) ? other : requested;
}

export async function resolveTracks(edit: Edit, plan: Plan) {
  const ids = new Set(Object.keys(plan.testing));
  if (plan.release) ids.add(plan.release.track);
  const aliases: Record<string, string> = {};
  if (![...ids].some(alternateTrack)) return { plan, aliases };
  const tracks = (await edit.get<{ tracks?: Track[] }>('tracks')).tracks ?? [];
  for (const id of ids) {
    const actual = selectTrack(id, tracks);
    if (actual !== id) {
      if (ids.has(actual))
        conflict(
          'TRACK_COLLISION',
          'Two requested tracks map to the same Google Play ID.',
          'Use the actual track ID consistently throughout the manifest.',
          { requested: id, actual },
        );
      aliases[id] = actual;
    }
  }
  const mapped = (id: string) => (Object.hasOwn(aliases, id) ? aliases[id]! : id);
  return {
    aliases,
    plan: {
      ...plan,
      testing: Object.fromEntries(
        Object.entries(plan.testing).map(([t, config]) => [mapped(t), config]),
      ),
      release: plan.release ? { ...plan.release, track: mapped(plan.release.track) } : undefined,
    },
  };
}
