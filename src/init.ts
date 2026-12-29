import { readdir } from 'node:fs/promises';
import { extname, join, relative, resolve, sep } from 'node:path';
import { inspectArtifact } from './android.js';
import { check, conflict } from './errors.js';
import { baseDir, readJson, writeNewJson } from './files.js';
import {
  imageTypes,
  isScreenshot,
  languageSchema,
  manifestSchema,
  type ImageSource,
  type Manifest,
} from './schema.js';
import { compose } from './text.js';

type InitOptions = {
  manifest: string;
  packageName?: string;
  artifact?: string;
  assets?: string;
  brief?: string;
  prepareImages?: boolean;
  metadataOnly?: boolean;
  track?: string;
  status?: string;
  versionCode?: string;
  userFraction?: number;
  defaultLanguage?: string;
  contactEmail?: string;
};
const fromRoot = (root: string, path: string) => relative(root, resolve(path)).split(sep).join('/');

async function discoverBuild() {
  const found = new Set<string>();
  // Search known output trees only. Never execute Gradle or pick "the newest"
  // when a project contains several release flavors.
  for (const dir of ['app/build/outputs', 'android/app/build/outputs', 'build/app/outputs']) {
    let entries: string[];
    try {
      entries = await readdir(dir, { recursive: true });
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code === 'ENOENT') continue;
      throw error;
    }
    for (const file of entries) {
      if (/release.*\.(aab|apk)$/i.test(file) && !/debug|unsigned|androidTest/i.test(file))
        found.add(join(dir, file));
    }
  }
  const bundles = [...found].filter((file) => /\.aab$/i.test(file));
  const candidates = bundles.length ? bundles : [...found];
  if (candidates.length > 1)
    conflict(
      'AMBIGUOUS_BUILD',
      'Multiple release artifacts found.',
      'Specify the intended file with --artifact.',
      { candidates },
    );
  return candidates[0];
}

async function scanImages(root: string, folder: string, prepare: boolean) {
  const listings: NonNullable<Manifest['listings']> = {};
  const imagePattern = prepare ? /\.(?:png|jpe?g|webp)$/i : /\.(?:png|jpe?g)$/i;
  function source(path: string): ImageSource {
    check(
      imagePattern.test(path),
      'Use .png or .jpg files, or include --prepare-images for .webp.',
      path,
    );
    const file = fromRoot(root, path);
    return prepare ? { file, prepare: true } : file;
  }
  const locales = await readdir(folder, { withFileTypes: true });
  for (const locale of locales) {
    if (locale.name.startsWith('.')) continue;
    const dir = join(folder, locale.name);
    check(locale.isDirectory(), 'Expected a directory per locale, e.g. ko-KR.', dir);
    const language = languageSchema.parse(locale.name);
    const images: Record<string, ImageSource | ImageSource[]> = {};
    for (const item of await readdir(dir, { withFileTypes: true })) {
      if (item.name.startsWith('.')) continue;
      const path = join(dir, item.name);
      const key = item.isFile() ? item.name.slice(0, -extname(item.name).length) : item.name;
      const type = imageTypes.find((t) => t === key);
      check(
        type && !images[key],
        'Unknown or duplicate image type. Use icon.png, featureGraphic.png or a screenshot directory.',
        path,
      );
      if (isScreenshot(type)) {
        check(item.isDirectory(), 'Expected a directory of numbered screenshots.', path);
        const shots = (await readdir(path))
          .filter((s) => !s.startsWith('.'))
          .sort((a, b) => a.localeCompare(b, 'en', { numeric: true }));
        check(shots.length, 'A declared screenshot directory cannot be empty.', path);
        images[type] = shots.map((s) => source(join(path, s)));
      } else {
        check(item.isFile(), 'Expected a single image file.', path);
        images[type] = source(path);
      }
    }
    check(Object.keys(images).length, 'Missing store images.', dir);
    listings[language] = { images };
  }
  check(Object.keys(listings).length, 'No asset language directories found.', folder);
  return listings;
}

export async function init(opts: InitOptions) {
  const root = baseDir(opts.manifest);
  check(!opts.prepareImages || opts.assets, '--prepare-images requires --assets.');
  check(
    !opts.metadataOnly ||
      !(
        opts.artifact ||
        opts.track ||
        opts.status ||
        opts.versionCode ||
        opts.userFraction !== undefined
      ),
    '--metadata-only cannot include release options.',
  );
  check(!(opts.versionCode && opts.artifact), 'Use either --version-code or --artifact.');
  const build =
    opts.metadataOnly || opts.versionCode ? undefined : (opts.artifact ?? (await discoverBuild()));
  const artifact = build ? fromRoot(root, build) : undefined;
  const info = artifact
    ? await inspectArtifact(root, artifact, { packageName: opts.packageName })
    : undefined;
  const packageName = opts.packageName ?? info?.packageName;
  check(
    packageName,
    'Provide --package or a signed --artifact when a single build cannot be discovered.',
  );
  const { listings, releaseNotes } = opts.brief
    ? compose(await readJson(opts.brief))
    : { listings: {}, releaseNotes: {} };
  const copy: NonNullable<Manifest['listings']> = { ...listings };
  if (opts.assets) {
    const items = await scanImages(root, opts.assets, !!opts.prepareImages);
    for (const [language, entry] of Object.entries(items))
      copy[language] = { ...copy[language], ...entry };
  }
  const details =
    opts.defaultLanguage || opts.contactEmail
      ? { defaultLanguage: opts.defaultLanguage, contactEmail: opts.contactEmail }
      : undefined;
  const metadata = details || Object.keys(copy).length;
  check(
    !opts.metadataOnly || metadata,
    'Supply --brief, --assets or contact details for metadata-only publishing.',
  );
  const releaseRequested = !!(
    artifact ||
    opts.versionCode ||
    opts.track ||
    opts.status ||
    opts.userFraction !== undefined ||
    !metadata
  );
  check(
    releaseRequested || !Object.keys(releaseNotes).length,
    'The brief contains release notes without a build. Supply --artifact or omit changes.',
  );
  const manifest = manifestSchema.parse({
    schemaVersion: 1,
    packageName,
    ...(details ? { details } : {}),
    ...(Object.keys(copy).length ? { listings: copy } : {}),
    ...(releaseRequested
      ? {
          release: {
            ...(opts.versionCode
              ? { versionCodes: [opts.versionCode] }
              : { artifact: artifact ?? 'app-release.aab' }),
            track: opts.track ?? 'internal',
            status: opts.status ?? 'draft',
            userFraction: opts.userFraction,
            ...(Object.keys(releaseNotes).length ? { releaseNotes } : {}),
          },
        }
      : {}),
  });
  if (opts.manifest !== '-') await writeNewJson(opts.manifest, manifest);
  return {
    file: opts.manifest === '-' ? null : opts.manifest,
    manifest,
    warnings:
      releaseRequested && !artifact && !opts.versionCode
        ? ['Template only. Set release.artifact to a signed build before running plan.']
        : [],
  };
}
