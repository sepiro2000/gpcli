import { test } from 'node:test';
import assert from 'node:assert/strict';
import { copyFile, mkdir, readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { ZipFile } from 'yazl';
import { createWriteStream } from 'node:fs';
import { pipeline } from 'node:stream/promises';
import { cli, fixture, base, app, artifact, assets, brief, json, png, workspace } from './helpers.mjs';
import { makePlan } from '../dist/plan.js';
import { compose } from '../dist/text.js';
import { manifestSchema } from '../dist/schema.js';
import { imageBytes } from '../dist/images.js';
import { inspectArtifact } from '../dist/android.js';
import { parse } from '../dist/commands.js';

test('CLI discovery, help, and generated schemas', async () => {
  const help = await cli(['--help']);
  assert.ok(help.commands.publish.flags.includes('confirm'));
  assert.equal((await cli(['version'])).version, help.version);
  const schema = await cli(['schema', 'manifest']);
  assert.deepEqual(schema, JSON.parse(await readFile('dist/manifest.schema.json', 'utf8')));
  assert.equal(schema.additionalProperties, false);
  assert.equal((await cli(['schema', 'brief'])).type, 'object');
  assert.equal((await cli(['doctor'])).auth.verified, 'not-checked');
});

test('commands reject unused or ambiguous flags and duplicate options', () => {
  for (const args of [
    ['publish', '--fooo'],
    ['plan', '--confirm', app],
    ['publish', '--confirm', app, '--confirm', app],
    ['publish', '--dry-run', '--confirm', app],
    ['plan', 'extra'],
    ['init', '--manifest', ''],
    ['inspect', '--manifest', '-', '--package', app],
    ['schema', 'nope'],
    ['toString'],
  ])
    assert.throws(() => parse(args), { code: 'USAGE' }, args.join(' '));
  assert.equal(parse(['plan', '-m', '-']).opts.manifest, '-');
});

test('offline plans read stdin and files, normalize CRLF, preserve Unicode and reject drift before auth', async (t) => {
  const dir = await workspace(t);
  const path = join(dir, 'description.txt');
  await writeFile(path, '기록을 남겨 보세요.\r\n한글 테스트\r\n');
  const body = { ...base, listings: { 'ko-KR': { fullDescription: { file: 'description.txt' } } } };
  const args = { cwd: dir, stdin: JSON.stringify(body) };
  const plan = await cli(['plan', '--manifest', '-'], args);
  assert.equal(plan.listings['ko-KR'].fullDescription, '기록을 남겨 보세요.\n한글 테스트');
  assert.equal(plan.committed, false);
  const again = await cli(['publish', '--dry-run', '-m', '-'], args);
  assert.deepEqual(again, plan);
  await writeFile(path, '새 설명');
  const drift = await cli(['diff', '--expect', plan.planId, '-m', '-'], { ...args, code: 4 });
  assert.equal(drift.code, 'PLAN_CHANGED');
  assert.notEqual(drift.details.planId, plan.planId);
  const bad = await cli(['plan', '-m', '-'], {
    cwd: dir,
    stdin: '{"private_key":"very_secret"',
    code: 2,
  });
  assert.equal(bad.code, 'INVALID_JSON');
  assert.ok(!JSON.stringify(bad).includes('very_secret'));
});

test('schema rejects unknown keys, invalid languages, tracks, conflicting artifacts and bad rollout settings', () => {
  const valid = { track: 'production', versionCodes: [1], status: 'completed' };
  for (const release of [
    { ...valid, track: '../production' },
    { ...valid, versionCodes: ['01'] },
    { ...valid, versionCodes: [1, '1'] },
    { ...valid, versionCodes: [2100000001] },
    { ...valid, status: 'inProgress' },
    { ...valid, userFraction: 1 },
    { ...valid, userFraction: 0.3 },
    { ...valid, artifact: 'test.aab' },
    { ...valid, mapping: 'a.txt' },
    { ...valid, versionCodes: undefined },
    { ...valid, name: '33\n' },
    { ...valid, inAppUpdatePriority: 6 },
    { ...valid, countryTargeting: { countries: ['KR'] } },
    { ...valid, status: 'halted', artifact: 'x.aab', versionCodes: undefined },
    {
      ...valid,
      status: 'inProgress',
      userFraction: 0.25,
      countryTargeting: { countries: ['US', 'US'] },
    },
  ])
    assert.equal(manifestSchema.safeParse({ ...base, release }).success, false, JSON.stringify(release));
  for (const extra of [
    {},
    { listings: {} },
    { details: {} },
    { packageName: 'one', details: { contactEmail: 'a@example.com' } },
    { details: { contactEmail: 'bad' } },
    { details: { contactWebsite: 'file:///tmp/a' } },
    { listings: { bad_lang: { title: 'my app' } } },
    { listings: { 'en-US': { description: 'unknown' } } },
    { listings: { ko: { images: { phoneScreenshots: [] } } } },
    { listings: { en: { video: 'https://example.com/' } } },
    { testing: { production: { googleGroups: ['test@example.com'] } } },
    { testing: { beta: { createClosedTrack: true } } },
    { testing: { alpha: { googleGroups: [] } } },
    { release: valid, credentials: 'hidden' },
  ])
    assert.equal(manifestSchema.safeParse({ ...base, ...extra }).success, false, JSON.stringify(extra));
  assert.ok(manifestSchema.parse({ ...base, release: valid }));
});

test('copy renderer works in multiple locales and counts Unicode characters', async () => {
  const copy = compose(brief);
  assert.equal(copy.listings['en-US'].title, 'My walking journal');
  assert.match(copy.listings['ko-KR'].fullDescription, /메모 — 산책/);
  assert.ok(!copy.releaseNotes['en-US']);
  assert.deepEqual(await cli(['compose', '--brief', '-'], { stdin: JSON.stringify(brief) }), copy);
  const release = {
    track: 'internal',
    status: 'draft',
    versionCodes: ['45'],
    releaseNotes: { 'ko-KR': '🌳'.repeat(500) },
  };
  await makePlan({ ...base, release }, '.');
  for (const [key, max] of [
    ['title', 30],
    ['shortDescription', 80],
    ['fullDescription', 4000],
  ]) {
    await makePlan({ ...base, listings: { ko: { [key]: '가'.repeat(max) } } }, '.');
    await assert.rejects(makePlan({ ...base, listings: { ko: { [key]: '가'.repeat(max + 1) } } }, '.'), {
      code: 'INVALID_INPUT',
    });
  }
  await assert.rejects(makePlan({ ...base, listings: { ko: { title: 'a\nb' } } }, '.'), /single line/);
  await assert.rejects(
    makePlan({ ...base, release: { ...release, releaseNotes: { ko: '🌳'.repeat(501) } } }, '.'),
    /500/,
  );
  await assert.rejects(
    makePlan({ ...base, listings: { ko: { fullDescription: '-----BEGIN PRIVATE KEY-----' } } }, '.'),
    /credential/,
  );
});

test('real AAB and APK report the same manifest and their distinct signing markers', async () => {
  for (const [file, marker] of [
    ['test.aab', 'jar'],
    ['test.apk', 'apkSigningBlock'],
  ]) {
    const info = await inspectArtifact('.', fixture(file));
    assert.equal(info.packageName, app);
    assert.equal(info.versionCode, '2345');
    assert.equal(info.versionName, '2.3.45');
    assert.equal(info.targetSdk, '35');
    assert.deepEqual(info.permissions, ['android.permission.INTERNET']);
    assert.equal(info.signingMarker, marker);
    assert.equal(info.debuggable, false);
    assert.match(info.sha256, /^[a-f0-9]{64}$/);
    const plan = await makePlan(
      {
        ...base,
        release: {
          track: 'internal',
          status: 'draft',
          artifact: fixture(file),
          retainVersionCodes: [111],
        },
      },
      '.',
    );
    assert.deepEqual(plan.release.body.versionCodes, ['2345', '111']);
  }
  await assert.rejects(inspectArtifact('.', artifact, { packageName: 'com.wrong.target' }), {
    code: 'PACKAGE_MISMATCH',
  });
});

test('damaged or incomplete builds fail offline', async (t) => {
  const dir = await workspace(t);
  await writeFile(join(dir, 'bad.aab'), 'not a zip');
  await assert.rejects(inspectArtifact(dir, 'bad.aab'), { code: 'INVALID_ARTIFACT' });
  const zip = new ZipFile();
  zip.addBuffer(Buffer.from('bad content'), 'BundleConfig.pb');
  const written = pipeline(zip.outputStream, createWriteStream(join(dir, 'empty.aab')));
  zip.end();
  await written;
  await assert.rejects(inspectArtifact(dir, 'empty.aab'), /Missing/);
  await assert.rejects(inspectArtifact(dir, 'foo.zip'), /\.aab/);
});

test('init discovers a unique Android release, images in numeric order and contact data', async (t) => {
  const dir = await workspace(t);
  await assets(dir);
  const output = join(dir, 'app/build/outputs/bundle/release');
  await mkdir(output, { recursive: true });
  await copyFile(artifact, join(output, 'release.aab'));
  const args = [
    'init',
    '--brief',
    'brief.json',
    '--assets',
    'store',
    '--contact-email',
    'help@example.org',
    '--default-language',
    'ko-KR',
  ];
  const { manifest } = await cli(args, { cwd: dir });
  assert.equal(manifest.packageName, app);
  assert.equal(manifest.release.track, 'internal');
  assert.equal(manifest.release.status, 'draft');
  assert.equal(manifest.details.defaultLanguage, 'ko-KR');
  assert.deepEqual(manifest.listings['ko-KR'].images.phoneScreenshots, [
    'store/ko-KR/phoneScreenshots/2.png',
    'store/ko-KR/phoneScreenshots/10.png',
  ]);
  const plan = await cli(['plan', '-m', join(dir, 'gpcli.json')]);
  assert.equal(plan.images.length, 3);
  assert.equal(plan.release.body.releaseNotes[0].language, 'ko-KR');
  assert.equal((await cli(args, { cwd: dir, code: 4 })).code, 'FILE_EXISTS');
  await copyFile(artifact, join(output, 'other-release.aab'));
  assert.equal((await cli(['init'], { cwd: dir, code: 4 })).code, 'AMBIGUOUS_BUILD');
  const only = await cli(['init', '--metadata-only', '--package', app, '--assets', 'store', '-m', '-'], {
    cwd: dir,
  });
  assert.ok(!only.manifest.release);
  assert.equal(only.file, null);
});

test('image conversion is deterministic, checks pixels and does not modify the input', async (t) => {
  const dir = await workspace(t);
  const path = join(dir, 'original.png');
  await png(path, 1200, 760);
  const bytes = await readFile(path);
  await assert.rejects(imageBytes(dir, 'icon', path), /512/);
  await assert.rejects(imageBytes(dir, 'phoneScreenshots', path), /alpha/);
  const { info } = await imageBytes(dir, 'icon', { file: path, prepare: true, aiGenerated: false });
  assert.equal(info.width, 512);
  assert.equal(info.height, 512);
  assert.equal(info.mime, 'image/png');
  assert.equal(info.aiGenerated, false);
  const thumb = await cli(['image', '--type', 'icon', '--file', path, '--out', 'icon.png'], {
    cwd: dir,
  });
  assert.equal(thumb.sha256, info.sha256);
  assert.equal((await imageBytes(dir, 'icon', 'icon.png')).info.sha256, info.sha256);
  assert.deepEqual(await readFile(path), bytes);
  await writeFile(path, bytes.subarray(0, 100));
  await assert.rejects(imageBytes(dir, 'phoneScreenshots', { file: path, prepare: true }), {
    code: 'INVALID_IMAGE',
  });
  await png(path, 480, 1200, 3);
  await assert.rejects(imageBytes(dir, 'phoneScreenshots', path), /aspect ratio/);
  await png(path, 500, 900, 3);
  await assert.rejects(
    makePlan({ ...base, listings: { ko: { images: { phoneScreenshots: [path, path] } } } }, dir),
    /Duplicate/,
  );
});

test('publish gates reject a wrong target and form-factor production before auth', async () => {
  const stdin = JSON.stringify({
    ...base,
    release: { track: 'wear:production', status: 'inProgress', userFraction: 0.1, versionCodes: ['42'] },
  });
  const args = ['publish', '-m', '-'];
  assert.equal(
    (await cli([...args, '--confirm', 'dev.wrong.app'], { stdin, code: 4 })).code,
    'CONFIRM_PACKAGE',
  );
  assert.equal((await cli([...args, '--confirm', app], { stdin, code: 4 })).code, 'PRODUCTION_GUARD');
  assert.equal((await cli(['doctor', '--online'], { code: 3 })).code, 'AUTH_FAILED');
  const dry = await cli(['share', '--artifact', artifact, '--dry-run']);
  assert.equal(dry.packageName, app);
});

test('credential files cannot be passed as an accidental store description', async (t) => {
  const dir = await workspace(t);
  await json(join(dir, 'bad.json'), { private_key: 'secret' });
  await assert.rejects(
    makePlan({ ...base, listings: { ko: { fullDescription: { file: 'bad.json' } } } }, dir),
    /credential/,
  );
});

test('packaged examples work offline and schema patterns are portable across agent runtimes', async () => {
  const schema = await cli(['schema']);
  const pattern = schema.properties.release.properties.track.pattern;
  assert.doesNotMatch(pattern, /\\p\{/);
  for (const name of ['internal', '테스트 트랙', 'wear:production', '1st-stage']) {
    assert.ok(new RegExp(pattern, 'u').test(name));
    assert.ok(
      manifestSchema.safeParse({
        ...base,
        release: { track: name, versionCodes: ['7'], status: 'draft' },
      }).success,
    );
  }
  for (const file of ['store', 'rollout']) {
    const plan = await cli(['plan', '-m', 'examples/' + file + '.json']);
    assert.equal(plan.state, 'planned');
    assert.equal(plan.committed, false);
  }
  const copy = await cli(['compose', '--brief', 'examples/brief.json']);
  assert.ok(copy.listings['ko-KR'].title);
  assert.ok((await cli(['guide'])).markdown.includes('gpcli publish'));
});
