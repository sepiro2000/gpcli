import type { Edit } from './edit.js';
import { CliError, conflict, EXIT } from './errors.js';
import { canonical } from './files.js';
import type { Release, TrackRelease } from './plan.js';
import type { Action } from './store.js';
import { segment } from './transport.js';
import { uploadFile } from './upload.js';

type Binary = { versionCode: number; sha256?: string; binary?: { sha256?: string } };
export type Track = { track: string; releases?: TrackRelease[] };

function checkBinary(remote: Binary, local: NonNullable<Release['artifact']>) {
  if (String(remote?.versionCode) !== local.versionCode)
    throw new CliError(
      'VERSION_MISMATCH',
      'Google Play returned a different version code from the build manifest.',
      EXIT.api,
    );
  const hash = remote.sha256 ?? remote.binary?.sha256;
  if (!hash || hash.toLowerCase() !== local.sha256)
    conflict(
      'VERSION_CONFLICT',
      `Version ${local.versionCode} does not match the selected file on Google Play.`,
      'Use a new versionCode for a different binary. To promote an existing build, supply versionCodes only.',
    );
}

async function uploadActions(edit: Edit, root: string, release: Release, warnings: string[]) {
  const { artifact, mapping, nativeSymbols } = release;
  const actions: Action[] = [];
  if (!artifact) return actions;
  const resource = artifact.kind === 'aab' ? 'bundles' : 'apks';
  const existing = (await edit.get<{ bundles?: Binary[]; apks?: Binary[] }>(resource))[resource] ?? [];
  const found = existing.find((b) => String(b.versionCode) === artifact.versionCode);
  if (found) {
    checkBinary(found, artifact);
    if (mapping || nativeSymbols)
      warnings.push('Existing build reused. Debug files are only attached during a new binary upload.');
    return actions;
  }
  actions.push({
    change: { operation: resource + '.upload', target: artifact.versionCode, after: artifact },
    apply: async () => {
      const result = await uploadFile<Binary>(edit.client, edit.path + '/' + resource, root, artifact);
      checkBinary(result, artifact);
    },
  });
  for (const [type, file] of [
    ['proguard', mapping],
    ['nativeCode', nativeSymbols],
  ] as const) {
    if (!file) continue;
    const target = `apks/${artifact.versionCode}/deobfuscationFiles/${type}`;
    actions.push({
      change: { operation: 'deobfuscationfiles.upload', target, after: file },
      apply: async () => {
        const result = await uploadFile<{ deobfuscationFile?: { symbolType?: string } }>(
          edit.client,
          edit.path + '/' + target,
          root,
          file,
        );
        if (result?.deobfuscationFile?.symbolType !== type)
          throw new CliError(
            'INVALID_RESPONSE',
            'Missing or inconsistent debug file type from Google Play.',
            EXIT.api,
          );
      },
    });
  }
  return actions;
}

const versions = (r: TrackRelease) => [...(r.versionCodes ?? [])].map(String).sort();
const sameVersions = (a: TrackRelease, b: TrackRelease) =>
  canonical(versions(a)) === canonical(versions(b));

function mergedRelease(old: TrackRelease | undefined, desired: TrackRelease): TrackRelease {
  const next = { ...old, ...desired };
  if (old?.releaseNotes && desired.releaseNotes) {
    const notes = new Map([...old.releaseNotes, ...desired.releaseNotes].map((n) => [n.language, n]));
    next.releaseNotes = [...notes.values()];
  }
  if (!['inProgress', 'halted'].includes(next.status)) delete next.userFraction;
  if (next.status !== 'inProgress') delete next.countryTargeting;
  return next;
}

function normalized(r: TrackRelease) {
  return canonical({
    ...r,
    versionCodes: versions(r),
    inAppUpdatePriority: r.inAppUpdatePriority ?? 0,
    releaseNotes: [...(r.releaseNotes ?? [])].sort((a, b) => a.language.localeCompare(b.language)),
    countryTargeting: r.countryTargeting
      ? {
          includeRestOfWorld: r.countryTargeting.includeRestOfWorld ?? false,
          countries: [...(r.countryTargeting.countries ?? [])].sort(),
        }
      : undefined,
  });
}

export async function releaseActions(
  edit: Edit,
  root: string,
  release: Release,
  creating: Set<string>,
  warnings: string[],
) {
  const { track, body } = release;
  const target = 'tracks/' + segment(track);
  const before = creating.has(track) ? [] : ((await edit.get<Track>(target)).releases ?? []);
  const active = before.find((r) => sameVersions(r, body));
  if (body.status === 'halted' && (!active || active.status === 'draft'))
    conflict(
      'NO_ACTIVE_RELEASE',
      'Only an active version on this track can be halted.',
      'Inspect the track and specify the complete set of active versionCodes.',
    );
  const after = mergedRelease(active, body);
  const actions = await uploadActions(edit, root, release, warnings);
  if (active && normalized(active) === normalized(after)) return actions;
  const replace = before.some(
    (r) =>
      r !== active &&
      (r.status !== 'completed' ||
        (versions(r).length > 1 && versions(r).some((v) => !body.versionCodes.includes(v)))),
  );
  actions.push({
    change: { operation: 'tracks.update', target, before, after, replace },
    apply: () => edit.write('PUT', target, { track, releases: [after] }),
  });
  return actions;
}
