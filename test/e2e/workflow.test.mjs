import { test } from 'node:test';
import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { createWriteStream } from 'node:fs';
import { pipeline } from 'node:stream/promises';
import { ZipFile } from 'yazl';
import { cli, app, base, fixture, artifact, assets, workspace, json, png } from '../helpers.mjs';
import { server } from './server.mjs';

async function setup(t) {
  const cwd = await workspace(t);
  const play = await server(t);
  const run = (args, code = 0, stdin) => cli(args, { cwd, code, api: play.api, stdin });
  const manifest = (data) => json(join(cwd, 'gpcli.json'), data);
  return { cwd, play, run, manifest };
}

test('agent workflow previews, uploads, validates, commits once and converges', async (t) => {
  const { cwd, play, run, manifest } = await setup(t);
  await assets(cwd);
  const { manifest: input } = await run([
    'init',
    '--artifact',
    artifact,
    '--assets',
    'store',
    '--brief',
    'brief.json',
    '--track',
    'friends',
    '--status',
    'completed',
    '--contact-email',
    'team@example.org',
    '--default-language',
    'ko-KR',
    '-m',
    '-',
  ]);
  input.testing = { friends: { createClosedTrack: true, googleGroups: ['studio@example.org'] } };
  input.review = 'defer';
  input.listings['ko-KR'].images.icon = { file: 'store/ko-KR/icon.png', aiGenerated: true };
  input.release.mapping = 'mapping.txt';
  await writeFile(join(cwd, 'mapping.txt'), 'demo.Source -> a:\n');
  const symbols = new ZipFile();
  symbols.addBuffer(Buffer.from('fixture symbols'), 'arm64-v8a/libdemo.so.dbg');
  const zipped = pipeline(symbols.outputStream, createWriteStream(join(cwd, 'symbols.zip')));
  symbols.end();
  await zipped;
  input.release.nativeSymbols = 'symbols.zip';
  await manifest(input);
  const plan = await run(['plan']);
  assert.equal(play.requests.length, 0);
  const before = structuredClone(play.store);
  const diff = await run(['diff', '--expect', plan.planId]);
  assert.equal(diff.state, 'previewed');
  assert.ok(diff.changes.some((c) => c.operation === 'tracks.create'));
  assert.equal(play.edits.size, 0);
  assert.ok(!play.requests.some((r) => r.path.startsWith('/upload/')));
  const pins = ['--expect', plan.planId, '--expect-diff', diff.diffId];
  const validation = await run(['validate', ...pins]);
  assert.equal(validation.state, 'validated');
  assert.equal(validation.committed, false);
  assert.deepEqual(play.store, before);
  assert.equal(play.edits.size, 0);
  const sent = await run(['publish', '--confirm', app, ...pins]);
  assert.equal(sent.committed, true);
  assert.equal(play.edits.size, 0);
  assert.equal(play.store.details.contactWebsite, 'https://example.org');
  assert.equal(play.store.details.contactEmail, 'team@example.org');
  assert.equal(play.store.listings['ko-KR'].video, before.listings['ko-KR'].video);
  assert.equal(play.store.listings['en-US'].title, 'My walking journal');
  assert.deepEqual(play.store.tracks.friends.releases[0].versionCodes, ['2345']);
  assert.deepEqual(play.store.tracks.friends.releases[0].releaseNotes, [
    { language: 'ko-KR', text: input.release.releaseNotes['ko-KR'] },
  ]);
  assert.deepEqual(play.store.testers.friends.googleGroups, ['studio@example.org']);
  assert.equal(play.store.images['/listings/ko-KR/phoneScreenshots'].length, 2);
  assert.equal(
    play.store.images['/listings/ko-KR/icon'][0].aiGeneratedState,
    'aiGeneratedStateAiGeneratedDeveloperAttested',
  );
  assert.equal(play.store.bundles.length, 1);
  const repeated = await run(['publish', '--confirm', app]);
  assert.equal(repeated.state, 'unchanged');
  assert.equal(repeated.committed, false);
  assert.equal(play.edits.size, 0);
  const commits = play.requests.filter((r) => r.path.endsWith(':commit'));
  assert.equal(commits.length, 1);
  assert.equal(commits[0].query.changesNotSentForReview, 'true');
  assert.equal(play.requests.filter((r) => r.path.includes('deobfuscationFiles')).length, 4);
  const snapshot = await run([
    'inspect',
    '--artifacts',
    '--images',
    '--testers',
    'friends',
    '--countries',
    'friends',
  ]);
  assert.equal(snapshot.images.length, 3);
  assert.equal(snapshot.bundles[0].sha256, plan.release.artifact.sha256);
  assert.equal(snapshot.countryAvailability.countries[0].countryCode, 'KR');
  const start = play.requests.length;
  const status = await run(['status']);
  assert.equal(status.releases[0].releaseLifecycleState, 'RELEASE_LIFECYCLE_STATE_IN_REVIEW');
  const doctor = await run(['doctor', '--online', '--package', app, '--track', 'friends']);
  assert.equal(doctor.auth.verified, 'releases.list');
  assert.equal(play.requests.length, start + 2);
  assert.ok(play.requests.slice(start).every((r) => r.method === 'GET' && !r.path.includes('/edits')));
});

test('replacements require intent, remote pins detect drift and failures discard the entire edit', async (t) => {
  const { cwd, play, run, manifest } = await setup(t);
  await assets(cwd);
  play.store.testers.internal = { googleGroups: ['before@example.org'] };
  const key = '/listings/ko-KR/phoneScreenshots';
  const original = [{ id: '1', sha256: 'a'.repeat(64) }];
  play.store.images[key] = original;
  const input = {
    ...base,
    testing: { internal: { googleGroups: ['new@example.org'] } },
    listings: {
      'ko-KR': {
        images: {
          phoneScreenshots: [
            'store/ko-KR/phoneScreenshots/2.png',
            'store/ko-KR/phoneScreenshots/10.png',
          ],
        },
      },
    },
  };
  await manifest(input);
  const diff = await run(['diff']);
  assert.ok(diff.requires.includes('--allow-replace'));
  const publish = ['publish', '--confirm', app];
  assert.equal((await run(publish, 4)).code, 'REPLACE_GUARD');
  assert.ok(!play.requests.some((r) => r.method === 'PUT'));
  play.store.testers.internal.googleGroups.push('other@example.org');
  assert.equal(
    (await run([...publish, '--allow-replace', '--expect-diff', diff.diffId], 4)).code,
    'PLAN_CHANGED',
  );
  play.fail = (r) =>
    r.method === 'POST' && r.path.endsWith(key) ? { status: 400, message: 'Bad pixels' } : null;
  const err = await run([...publish, '--allow-replace'], 5);
  assert.equal(err.code, 'PLAY_REJECTED');
  assert.equal(err.details.step, 'images.replace');
  assert.equal(err.details.editState, 'discarded');
  assert.deepEqual(play.store.images[key], original);
  assert.equal(play.edits.size, 0);
  play.fail = null;
  assert.equal((await run([...publish, '--allow-replace'])).state, 'committed');
  assert.equal(play.store.images[key].length, 2);
  const uploaded = play.requests.filter((r) => r.method === 'POST' && r.path.endsWith(key)).length;
  await png(join(cwd, 'new.png'), 720, 1440, 3, '#135');
  input.listings['ko-KR'].images.phoneScreenshots.push('new.png');
  await manifest(input);
  const appended = await run(publish);
  assert.deepEqual(
    appended.changes.map((c) => c.operation),
    ['images.append'],
  );
  assert.equal(play.store.images[key].length, 3);
  assert.equal(
    play.requests.filter((r) => r.method === 'POST' && r.path.endsWith(key)).length,
    uploaded + 1,
  );
});

test('APK, rollout control, review conflict and ambiguous commit', async (t) => {
  const { play, run, manifest } = await setup(t);
  const target = {
    track: 'production',
    status: 'inProgress',
    userFraction: 0.05,
    artifact: fixture('test.apk'),
    name: 'rc',
    releaseNotes: { en: 'A release' },
  };
  await manifest({ ...base, release: target });
  const publish = ['publish', '--confirm', app, '--allow-production'];
  const sent = await run(publish);
  assert.equal(sent.committed, true);
  assert.equal(play.store.apks.length, 1);
  assert.equal(play.store.tracks.production.releases[0].userFraction, 0.05);
  assert.equal((await run(publish)).state, 'unchanged');
  const update = { track: 'production', versionCodes: [2345], status: 'halted' };
  await manifest({ ...base, release: update });
  const halted = await run(publish);
  assert.equal(halted.state, 'committed');
  const current = play.store.tracks.production.releases[0];
  assert.equal(current.status, 'halted');
  assert.equal(current.name, 'rc');
  assert.equal(current.releaseNotes[0].text, 'A release');
  await manifest({ ...base, release: { ...update, status: 'completed' } });
  play.fail = (r) =>
    r.path.endsWith(':commit')
      ? { status: 400, message: 'Already in review.', reason: 'CHANGES_ALREADY_IN_REVIEW' }
      : null;
  const blocked = await run(publish, 4);
  assert.equal(blocked.code, 'IN_REVIEW');
  assert.equal(blocked.details.editState, 'discarded');
  assert.equal(play.edits.size, 0);
  play.fail = (r) => (r.path.endsWith(':commit') ? { status: 503, message: 'temporary' } : null);
  const unknown = await run(publish, 7);
  assert.equal(unknown.code, 'OUTCOME_UNKNOWN');
  assert.equal(unknown.retryable, false);
  assert.equal(unknown.details.editState, 'unknown');
  assert.equal(play.edits.size, 1);
  assert.equal(play.requests.filter((r) => r.path.endsWith(':commit')).length, 4);
  assert.ok(play.requests.at(-1).path.endsWith(':commit'));
});

test('version collisions and validation errors cannot commit. Credentials stay out of output', async (t) => {
  const { play, run, manifest } = await setup(t);
  await manifest({ ...base, release: { track: 'internal', artifact, status: 'draft' } });
  play.store.bundles.push({ versionCode: 2345, sha256: 'f'.repeat(64) });
  const publish = ['publish', '--confirm', app];
  assert.equal((await run(publish, 4)).code, 'VERSION_CONFLICT');
  assert.ok(!play.requests.some((r) => r.path.startsWith('/upload')));
  play.store.bundles.length = 0;
  play.fail = (r) => (r.path.endsWith(':validate') ? { status: 400, message: 'needs consent' } : null);
  const invalid = await run(publish, 5);
  assert.equal(invalid.details.editState, 'discarded');
  assert.equal(play.store.bundles.length, 0);
  assert.ok(!play.requests.some((r) => r.path.endsWith(':commit')));
  play.fail = () => ({ status: 403, message: 'Bearer mock-bearer-credential upload_id=private' });
  const denied = await run(['diff'], 3);
  assert.equal(denied.code, 'ACCESS_DENIED');
  assert.ok(!denied.message.includes('private'));
});

test('sharing and safety submissions have distinct explicit gates and never open edits', async (t) => {
  const { play, run } = await setup(t);
  const csv =
    'Question ID (machine readable),Response ID (machine readable),Response value,Answer requirement,Human-friendly question label\r\nPSL_TEST,,FALSE,REQUIRED,"two\nlines"\r\n';
  const args = ['data-safety', '--package', app, '--csv', '-'];
  const preview = await run([...args, '--dry-run'], 0, csv);
  assert.equal(preview.rows, 1);
  assert.equal((await run([...args, '--confirm', app], 2, csv)).code, 'INVALID_INPUT');
  assert.equal(
    (await run([...args, '--confirm', app, '--expect', preview.planId], 4, csv.replace('FALSE', 'TRUE')))
      .code,
    'PLAN_CHANGED',
  );
  assert.equal(play.requests.length, 0);
  const submit = await run([...args, '--confirm', app, '--expect', preview.planId], 0, csv);
  assert.equal(submit.state, 'submitted');
  assert.equal(play.safety, csv);
  for (const file of [fixture('test.apk'), artifact]) {
    const shared = await run(['share', '--artifact', file, '--confirm', app]);
    assert.equal(shared.state, 'shared');
    assert.equal(shared.downloadUrl, 'https://play.google.com/apps/test/fixture');
  }
  assert.equal(play.requests.length, 3);
  assert.ok(play.requests.every((r) => !r.path.includes('/edits')));
});

test('large file resumes after a real HTTP 503 and a partial acknowledgement', async (t) => {
  const { cwd, play, run, manifest } = await setup(t);
  const file = join(cwd, 'large.zip');
  const archive = new ZipFile();
  archive.addBuffer(Buffer.alloc(8 * 1024 * 1024 + 8192, 0x24), 'arm64-v8a/libapp.so.dbg', {
    compress: false,
  });
  const result = pipeline(archive.outputStream, createWriteStream(file));
  archive.end();
  await result;
  await manifest({
    ...base,
    release: { artifact, track: 'internal', status: 'draft', nativeSymbols: file },
  });
  const response = await run(['validate']);
  assert.equal(response.state, 'validated');
  assert.equal(play.session.probes, 1);
  const { readFile } = await import('node:fs/promises');
  assert.deepEqual(play.session.bytes, await readFile(file));
  assert.equal(play.edits.size, 0);
});

test('promote a known version with no upload, then find the exact release by version code', async (t) => {
  const { play, run } = await setup(t);
  const input = await run([
    'init',
    '--package',
    app,
    '--version-code',
    '2345',
    '--track',
    'production',
    '--status',
    'inProgress',
    '--user-fraction',
    '0.1',
  ]);
  assert.ok(!input.manifest.release.artifact);
  assert.deepEqual(input.manifest.release.versionCodes, ['2345']);
  const sent = await run(['publish', '--allow-production', '--confirm', app]);
  assert.equal(sent.committed, true);
  assert.ok(!play.requests.some((r) => r.path.startsWith('/upload/')));
  assert.equal(play.store.tracks.production.releases[0].userFraction, 0.1);
  const release = await run(['status', '--version-code', '2345']);
  assert.equal(release.found, true);
  assert.equal(release.releases[0].activeArtifacts[0].versionCode, 2345);
  const absent = await run(['status', '--version-code', '123']);
  assert.equal(absent.found, false);
  assert.deepEqual(absent.releases, []);
});

test('internal track IDs resolve within a form factor and require a pinned diff if changed', async (t) => {
  const { play, run, manifest } = await setup(t);
  play.store.tracks['wear:qa'] = { track: 'wear:qa' };
  const data = {
    ...base,
    release: { track: 'wear:internal', versionCodes: ['2345'], status: 'draft' },
    testing: { 'wear:internal': { googleGroups: ['team@example.org'] } },
  };
  await manifest(data);
  const diff = await run(['diff']);
  assert.deepEqual(diff.trackAliases, { 'wear:internal': 'wear:qa' });
  assert.equal(diff.track, 'wear:qa');
  assert.ok(diff.requires.includes('--expect-diff ' + diff.diffId));
  assert.equal((await run(['publish', '--confirm', app], 4)).code, 'TRACK_ALIAS_GUARD');
  assert.ok(!play.requests.some((r) => r.method === 'PUT'));
  await run(['publish', '--confirm', app, '--expect-diff', diff.diffId]);
  assert.equal(play.store.tracks['wear:qa'].releases[0].status, 'draft');
  assert.deepEqual(play.store.testers['wear:qa'].googleGroups, ['team@example.org']);
  const exact = await run(['status', '--version-code', '2345']);
  assert.equal(exact.found, true);
  assert.equal(exact.track, 'wear:qa');
  assert.equal(exact.requestedTrack, 'wear:internal');
  assert.equal((await run(['inspect', '--testers', 'wear:internal'])).testers.track, 'wear:qa');
  assert.equal((await run(['doctor', '--online', '--manifest', 'gpcli.json'])).track, 'wear:qa');
  data.testing['wear:qa'] = { googleGroups: ['extra@example.org'] };
  await manifest(data);
  assert.equal((await run(['diff'], 4)).code, 'TRACK_COLLISION');
  play.store.tracks['wear:internal'] = { track: 'wear:internal' };
  const separate = await run(['diff']);
  assert.equal(separate.track, 'wear:internal');
  assert.ok(!separate.trackAliases);
  assert.equal(
    (await run(['publish', '--confirm', app, '--expect-diff', diff.diffId], 4)).code,
    'PLAN_CHANGED',
  );
  assert.ok(!play.store.tracks.internal.releases);
});

test('inspect exports a reusable text manifest, preserves untouched fields and refuses remote file references', async (t) => {
  const { play, run, manifest } = await setup(t);
  const args = ['inspect', '--package', app, '--out', 'store.json'];
  const snapshot = await run(args);
  assert.equal(snapshot.metadata.file, 'store.json');
  const saved = snapshot.metadata.manifest;
  assert.deepEqual(saved.details, play.store.details);
  assert.equal(saved.listings['ko-KR'].title, '기존 앱');
  assert.ok(!saved.release && !saved.testing && !saved.listings['ko-KR'].images);
  assert.equal(play.edits.size, 0);
  const count = play.requests.length;
  assert.equal((await run(args, 4)).code, 'FILE_EXISTS');
  assert.equal(play.requests.length, count);
  const first = await run(['plan', '-m', 'store.json']);
  assert.equal(first.planId, snapshot.metadata.planId);
  assert.deepEqual((await run(['diff', '-m', 'store.json'])).changes, []);
  saved.listings['ko-KR'].shortDescription = '다시 쓴 설명';
  await manifest(saved);
  const diff = await run(['diff']);
  assert.equal(diff.changes.length, 1);
  assert.deepEqual(diff.changes[0].after, { shortDescription: '다시 쓴 설명' });
  const check = await run(['inspect', '--package', app, '--out', '-']);
  assert.equal(check.metadata.file, null);
  assert.equal(check.metadata.planId, snapshot.metadata.planId);
  play.store.listings['ko-KR'].fullDescription = { file: 'credentials.json' };
  const invalid = await run(['inspect', '--package', app, '--out', 'blocked.json'], 2);
  assert.equal(invalid.code, 'INVALID_INPUT');
  assert.equal(play.edits.size, 0);
  assert.ok(!play.requests.some((r) => r.path.endsWith(':commit')));
});
