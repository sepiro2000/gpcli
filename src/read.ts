import { withEdit } from './edit.js';
import { check, CliError } from './errors.js';
import { checkNewFile, writeNewJson } from './files.js';
import { makePlan } from './plan.js';
import { alternateTrack, selectTrack } from './tracks.js';
import { imageTypes, languageSchema, manifestSchema, type Details } from './schema.js';
import type { Listing } from './store.js';
import type { Track } from './release.js';
import { api, credentialSource, type PlayClient, scope, segment } from './transport.js';

type ReleaseSummary = {
  releaseLifecycleState?: string;
  activeArtifacts?: { versionCode: number }[];
};

export async function status(
  client: PlayClient,
  packageName: string,
  track: string,
  versionCode?: string,
) {
  const get = (id: string) =>
    client.json<{ releases?: ReleaseSummary[] }>(
      'GET',
      `${api}/${segment(packageName)}/tracks/${segment(id)}/releases`,
    );
  let actual = track;
  const response = await get(track).catch((e) => {
    const other = alternateTrack(track);
    if (!(e instanceof CliError && e.code === 'NOT_FOUND' && other)) throw e;
    actual = other;
    return get(other);
  });
  const result = { packageName, track: actual, ...(actual !== track ? { requestedTrack: track } : {}) };
  const all = response.releases ?? [];
  if (!versionCode) return { ...result, releases: all };
  const releases = all.filter((r) =>
    r.activeArtifacts?.some((a) => String(a.versionCode) === versionCode),
  );
  return { ...result, versionCode, found: releases.length > 0, releases };
}

// Accept only raw strings from Play. A remote response must never become a
// file reference, a release operation, or a setting the user didn't export.
function literalFields(data: object, keys: string[]) {
  const selected: Record<string, string> = {};
  for (const key of keys) {
    const value = (data as Record<string, unknown>)[key];
    if (value == null || value === '') continue;
    check(typeof value === 'string', 'Expected a literal Play text field.', key);
    selected[key] = value;
  }
  return selected;
}

async function saveMetadata(
  out: string,
  state: { packageName: string; details: Details; listings: Listing[] },
) {
  const details = literalFields(state.details, [
    'contactEmail',
    'contactPhone',
    'contactWebsite',
    'defaultLanguage',
  ]);
  const listings: Record<string, Record<string, string>> = {};
  for (const row of state.listings) {
    const language = languageSchema.parse(row.language);
    check(!Object.hasOwn(listings, language), 'Duplicate language returned by Play.', language);
    const copy = literalFields(row, ['title', 'shortDescription', 'fullDescription', 'video']);
    if (Object.keys(copy).length) listings[language] = copy;
  }
  const manifest = manifestSchema.parse({
    schemaVersion: 1,
    packageName: state.packageName,
    ...(Object.keys(details).length ? { details } : {}),
    ...(Object.keys(listings).length ? { listings } : {}),
  });
  const { planId } = await makePlan(manifest, process.cwd());
  if (out !== '-') await writeNewJson(out, manifest);
  return { file: out === '-' ? null : out, planId, manifest };
}

type InspectOptions = {
  out?: string;
  images?: boolean;
  artifacts?: boolean;
  testers?: string;
  countries?: string;
};
export async function inspect(client: PlayClient, packageName: string, opts: InspectOptions) {
  if (opts.out && opts.out !== '-') await checkNewFile(opts.out);
  const state = await withEdit(client, packageName, async (edit) => {
    const details = await edit.get<Details>('details');
    const listings = (await edit.get<{ listings?: Listing[] }>('listings')).listings ?? [];
    const tracks = (await edit.get<{ tracks?: Track[] }>('tracks')).tracks ?? [];
    const extra: Record<string, unknown> = {};
    if (opts.images) {
      const images = [];
      for (const { language } of listings) {
        for (const type of imageTypes) {
          const set = await edit.get<{ images?: unknown[] }>(`listings/${segment(language)}/${type}`);
          if (set.images?.length) images.push({ language, type, images: set.images });
        }
      }
      extra.images = images;
    }
    for (const name of ['bundles', 'apks'] as const) {
      if (opts.artifacts) extra[name] = (await edit.get<Record<string, unknown[]>>(name))[name] ?? [];
    }
    if (opts.testers)
      extra.testers = {
        track: selectTrack(opts.testers, tracks),
        ...(await edit.get<object>('testers/' + segment(selectTrack(opts.testers, tracks)))),
      };
    if (opts.countries)
      extra.countryAvailability = {
        track: selectTrack(opts.countries, tracks),
        ...(await edit.get<object>(
          'countryAvailability/' + segment(selectTrack(opts.countries, tracks)),
        )),
      };
    return { packageName, details, listings, tracks, ...extra };
  });
  if (opts.out) return { ...state, metadata: await saveMetadata(opts.out, state) };
  return state;
}

export async function doctor(
  client: PlayClient,
  online: boolean,
  packageName?: string,
  track = 'production',
) {
  const checks = [
    {
      id: 'access',
      task: 'Enable the Google Play Android Developer API and grant this identity only the necessary app permissions.',
      url: 'https://developers.google.com/android-publisher/getting_started',
    },
    {
      id: 'app',
      task: 'Create the app in Play Console. Confirm developer verification, declarations, app signing, and the first signed upload.',
      url: 'https://support.google.com/googleplay/android-developer/answer/9859152',
    },
    {
      id: 'content',
      task: 'Check the privacy policy, Data safety, app access, ads, audience, content rating and required permission declarations.',
      url: 'https://support.google.com/googleplay/android-developer/answer/9859455',
    },
    {
      id: 'distribution',
      task: 'Check category, pricing, available countries, managed publishing, and any existing review in Play Console.',
      url: 'https://support.google.com/googleplay/android-developer/answer/9859348',
    },
    {
      id: 'testing',
      task: 'If required for this developer account, run closed testing and obtain production access.',
      url: 'https://support.google.com/googleplay/android-developer/answer/14151465',
    },
    {
      id: 'assets',
      task: 'Check the default store listing, support address, real screenshots, app icon and feature graphic.',
      url: 'https://support.google.com/googleplay/android-developer/answer/9866151',
    },
  ];
  let verified = 'not-checked';
  if (online) {
    if (packageName) {
      track = (await status(client, packageName, track)).track;
      verified = 'releases.list';
    } else {
      // No package specified. Only prove that a token can be obtained.
      await client.checkAuth();
      verified = 'token-available';
    }
  }
  return {
    node: process.version,
    auth: { source: credentialSource(), scope, verified },
    packageName,
    track,
    manualChecks: checks,
    note: 'The checklist is not an assertion of readiness. Only an actual edit tests write permissions.',
  };
}
