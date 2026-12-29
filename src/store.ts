import type { Edit } from './edit.js';
import { conflict, CliError, EXIT } from './errors.js';
import { canonical, verifyHash } from './files.js';
import { aiStates, imageBytes, type PlannedImage } from './images.js';
import type { ImageSet, Plan } from './plan.js';
import type { Details } from './schema.js';
import type { ListingText } from './text.js';
import { segment } from './transport.js';
import { uploadBytes } from './upload.js';

export type Action = {
  change: { operation: string; target: string; before?: unknown; after: unknown; replace?: boolean };
  apply: () => Promise<void>;
};
export type Listing = ListingText & { language: string };
type RemoteImage = { sha256?: string; aiGeneratedState?: string };
type ImageResponse = { image?: RemoteImage };
function aiState(image: PlannedImage) {
  return image.aiGenerated === undefined ? undefined : image.aiGenerated ? aiStates.yes : aiStates.no;
}
function hashHex(value?: string) {
  if (!value) return undefined;
  if (/^[0-9a-f]{64}$/i.test(value)) return value.toLowerCase();
  const hex = Buffer.from(value, 'base64').toString('hex');
  return hex.length === 64 ? hex : undefined;
}

async function imageAction(
  edit: Edit,
  root: string,
  set: ImageSet,
  isNew: boolean,
): Promise<Action | undefined> {
  const { language, type, files } = set;
  const resource = `listings/${segment(language)}/${type}`;
  const existing = isNew ? [] : ((await edit.get<{ images?: RemoteImage[] }>(resource)).images ?? []);
  const before = existing.map((i) => ({
    sha256: hashHex(i.sha256),
    aiGeneratedState: i.aiGeneratedState,
  }));
  const after = files.map((f) => ({ sha256: f.sha256, aiGeneratedState: aiState(f) }));
  const prefix = before.every(
    (v, i) =>
      v.sha256 === after[i]?.sha256 &&
      !!v.sha256 &&
      (!after[i]?.aiGeneratedState || v.aiGeneratedState === after[i]?.aiGeneratedState),
  );
  if (prefix && existing.length === files.length) return;
  const replace = !prefix && existing.length > 0;
  const upload = prefix ? files.slice(existing.length) : files;
  return {
    change: {
      operation: replace ? 'images.replace' : 'images.append',
      target: resource,
      before,
      after,
      replace,
    },
    apply: async () => {
      // Only delete the specified locale/type inside this uncommitted edit.
      if (replace) await edit.write('DELETE', resource);
      for (const file of upload) {
        const { info, bytes } = await imageBytes(root, type, file);
        verifyHash(info.sha256, file.sha256, file.file);
        const state = aiState(file);
        const response = await uploadBytes<ImageResponse>(
          edit.client,
          edit.path + '/' + resource,
          file.mime,
          bytes,
          state ? { aiGeneratedState: state } : {},
        );
        if (!response?.image)
          throw new CliError('INVALID_RESPONSE', 'Missing uploaded image.', EXIT.api);
        const hash = hashHex(response.image.sha256);
        if (hash) verifyHash(hash, file.sha256, file.file);
      }
    },
  };
}

function different<T extends object>(current: T, desired: T) {
  const keys = (Object.keys(desired) as (keyof T)[]).filter((k) => current[k] !== desired[k]);
  const select = (record: T) => Object.fromEntries(keys.map((k) => [k, record[k] ?? null]));
  return keys.length ? { before: select(current), after: select(desired) } : undefined;
}

export async function storeActions(edit: Edit, plan: Plan, root: string): Promise<Action[]> {
  const output: Action[] = [];
  const languages = new Set([...Object.keys(plan.listings), ...plan.images.map((i) => i.language)]);
  if (languages.size) {
    const existing = (await edit.get<{ listings?: Listing[] }>('listings')).listings ?? [];
    const remote = new Map(existing.map((l) => [l.language, l]));
    for (const language of [...languages].sort()) {
      const original = remote.get(language);
      const desired = plan.listings[language] ?? {};
      if (!original && !(desired.title && desired.shortDescription && desired.fullDescription)) {
        conflict(
          'INCOMPLETE_LISTING',
          `A new ${language} listing needs title, shortDescription and fullDescription.`,
          'Supply the complete copy or select an existing language.',
        );
      }
      const target = 'listings/' + segment(language);
      const delta = different<ListingText>(original ?? {}, desired);
      if (delta)
        output.push({
          change: { operation: original ? 'listings.patch' : 'listings.create', target, ...delta },
          apply: () => edit.write(original ? 'PATCH' : 'PUT', target, { language, ...delta.after }),
        });
    }
    for (const set of plan.images) {
      const action = await imageAction(edit, root, set, !remote.has(set.language));
      if (action) output.push(action);
    }
  }
  if (plan.details) {
    const current = await edit.get<Details>('details');
    const delta = different(current, plan.details);
    if (delta)
      output.push({
        change: { operation: 'details.patch', target: 'details', ...delta },
        apply: () => edit.write('PATCH', 'details', delta.after),
      });
  }
  return output;
}

export async function testingActions(edit: Edit, plan: Plan) {
  const actions: Action[] = [];
  const creating = new Set<string>();
  for (const track of Object.keys(plan.testing).sort()) {
    const { createClosedTrack, googleGroups } = plan.testing[track]!;
    if (createClosedTrack) {
      try {
        await edit.get('tracks/' + segment(track));
      } catch (e) {
        if (!(e instanceof CliError && e.code === 'NOT_FOUND')) throw e;
        const formFactor = track.startsWith('wear:')
          ? 'WEAR'
          : track.startsWith('automotive:')
            ? 'AUTOMOTIVE'
            : 'DEFAULT';
        const body = { track, type: 'CLOSED_TESTING', formFactor };
        creating.add(track);
        actions.push({
          change: { operation: 'tracks.create', target: track, after: body },
          apply: () => edit.write('POST', 'tracks', body),
        });
      }
    }
    if (!googleGroups) continue;
    const target = 'testers/' + segment(track);
    const existing = creating.has(track)
      ? []
      : ((await edit.get<{ googleGroups?: string[] }>(target)).googleGroups ?? []);
    const before = existing.map((s) => s.toLowerCase()).sort(),
      after = googleGroups.map((s) => s.toLowerCase()).sort();
    if (canonical(before) === canonical(after)) continue;
    actions.push({
      change: {
        operation: 'testers.update',
        target,
        before,
        after,
        replace: before.some((s) => !after.includes(s)),
      },
      apply: () => edit.write('PUT', target, { googleGroups: after }),
    });
  }
  return { actions, creating };
}
