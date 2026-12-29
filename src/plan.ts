import { extname, resolve } from 'node:path';
import { open } from 'node:fs/promises';
import { openPromise } from 'yauzl';
import { inspectArtifact, type Artifact } from './android.js';
import { check, CliError } from './errors.js';
import { baseDir, digest, fingerprint, MiB, readJson, type FileInfo } from './files.js';
import { imageBytes, type PlannedImage } from './images.js';
import { imageTypes, manifestSchema, production, type Manifest, type ImageType } from './schema.js';
import { sourceText, type ListingText, type ReleaseNote } from './text.js';

export type ImageSet = { language: string; type: ImageType; files: PlannedImage[] };
export type TrackRelease = Pick<
  NonNullable<Manifest['release']>,
  'name' | 'status' | 'userFraction' | 'inAppUpdatePriority' | 'countryTargeting'
> & {
  versionCodes: string[];
  releaseNotes?: ReleaseNote[];
};
export type Release = {
  track: string;
  body: TrackRelease;
  artifact?: Artifact;
  mapping?: FileInfo;
  nativeSymbols?: FileInfo;
};
type Desired = {
  packageName: string;
  review: 'submit' | 'defer';
  details?: Manifest['details'];
  listings: Record<string, ListingText>;
  images: ImageSet[];
  testing: NonNullable<Manifest['testing']>;
  release?: Release;
};
export type Plan = Desired & { planId: string; warnings: string[]; requires: string[] };

async function releasePlan(
  root: string,
  packageName: string,
  source: NonNullable<Manifest['release']>,
): Promise<Release> {
  const {
    track,
    artifact,
    versionCodes,
    retainVersionCodes,
    releaseNotes,
    mapping,
    nativeSymbols,
    ...settings
  } = source;
  const build = artifact ? await inspectArtifact(root, artifact, { packageName }) : undefined;
  const codes = build
    ? [build.versionCode, ...(retainVersionCodes ?? []).map(String)]
    : versionCodes!.map(String);
  check(
    new Set(codes).size === codes.length,
    'Do not repeat the uploaded version in retainVersionCodes.',
    'release.retainVersionCodes',
  );
  const body: TrackRelease = { ...settings, versionCodes: codes };
  if (releaseNotes) {
    body.releaseNotes = [];
    for (const language of Object.keys(releaseNotes).sort()) {
      const value = await sourceText(
        root,
        releaseNotes[language]!,
        'releaseNotes',
        `release.releaseNotes.${language}`,
      );
      body.releaseNotes.push({ language, text: value });
    }
  }
  const output: Release = { track, body, artifact: build };
  if (mapping) {
    output.mapping = await fingerprint(root, mapping, 2000 * MiB);
    const handle = await open(resolve(root, mapping), 'r');
    try {
      const header = Buffer.alloc(Math.min(256 * 1024, output.mapping.size));
      const { bytesRead } = await handle.read(header, 0, header.length, 0);
      const text = header.toString('utf8', 0, bytesRead);
      check(
        !text.includes('\0') && /^(?:# (?:compiler: (?:R8|D8)|pg_map_id:)|\S+ -> \S+:\s*$)/m.test(text),
        'Expected a ProGuard or R8 mapping file for this version.',
        mapping,
      );
    } finally {
      await handle.close();
    }
  }
  if (nativeSymbols) {
    check(
      extname(nativeSymbols).toLowerCase() === '.zip',
      'Native debug symbols must be a ZIP file.',
      nativeSymbols,
    );
    output.nativeSymbols = await fingerprint(root, nativeSymbols, 2000 * MiB);
    try {
      const zip = await openPromise(resolve(root, nativeSymbols), { autoClose: false });
      try {
        let symbols = false;
        for await (const entry of zip.eachEntry()) {
          check(
            !entry.isEncrypted() &&
              !/^(?:AndroidManifest\.xml|BundleConfig\.pb|classes\.dex)$/.test(entry.fileName),
            'Supply an unencrypted archive of native symbols, not an app binary.',
            nativeSymbols,
          );
          if (entry.uncompressedSize > 0 && /\.(?:so|sym|dbg|debug)$/i.test(entry.fileName))
            symbols = true;
        }
        check(symbols, 'Native symbols ZIP contains no .so, .sym, .dbg or .debug files.', nativeSymbols);
      } finally {
        zip.close();
      }
    } catch (e) {
      if (e instanceof CliError) throw e;
      throw new CliError('INVALID_SYMBOLS', 'Unable to read native symbols ZIP.');
    }
  }
  return output;
}

export async function makePlan(input: unknown, root: string): Promise<Plan> {
  const {
    packageName,
    details,
    testing = {},
    release,
    listings = {},
    review = 'submit',
  } = manifestSchema.parse(input);
  const warnings: string[] = [];
  const requires = ['--confirm ' + packageName];
  const desired: Desired = { packageName, review, details, listings: {}, images: [], testing };
  if (details || Object.keys(listings).length)
    warnings.push(
      'Store metadata and images affect the app across all tracks, even for test or draft releases.',
    );
  if (review === 'defer')
    warnings.push('Deferred changes may require manual submission from Play Console.');
  for (const language of Object.keys(listings).sort()) {
    const listing = listings[language]!;
    const copy: ListingText = {};
    for (const key of ['title', 'shortDescription', 'fullDescription'] as const) {
      if (listing[key] !== undefined)
        copy[key] = await sourceText(root, listing[key], key, `listings.${language}.${key}`);
    }
    if (listing.video) copy.video = listing.video;
    if (Object.keys(copy).length) desired.listings[language] = copy;
    for (const type of imageTypes) {
      const sources = listing.images?.[type];
      if (!sources) continue;
      const files: PlannedImage[] = [];
      for (const source of Array.isArray(sources) ? sources : [sources]) {
        const { info } = await imageBytes(root, type, source);
        check(
          !files.some((f) => f.sha256 === info.sha256),
          'Duplicate image within one screenshot set.',
          info.file,
        );
        files.push(info);
      }
      if (type === 'phoneScreenshots' && files.length < 2)
        warnings.push(
          `${language}: Google recommends at least two phone screenshots. This replaces the entire set.`,
        );
      desired.images.push({ language, type, files });
    }
  }
  if (desired.images.some((s) => s.files.some((f) => f.prepare)))
    warnings.push(
      'Prepared graphics are center-cropped, screenshots are never cropped. Review prepared images before publishing.',
    );
  if (release) {
    if (production(release.track)) requires.push('--allow-production');
    desired.release = await releasePlan(root, packageName, release);
    if (desired.release.artifact)
      warnings.push(
        'Signing metadata was detected. Google Play verifies signature validity and key ownership.',
      );
  }
  return { ...desired, planId: digest(desired), warnings, requires };
}

export async function loadPlan(file: string) {
  return makePlan(await readJson(file), baseDir(file));
}
