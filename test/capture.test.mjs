import { test } from 'node:test';
import assert from 'node:assert/strict';
import { join } from 'node:path';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { cli, app, png, workspace } from './helpers.mjs';
import { capture } from '../dist/capture.js';
import { imageBytes } from '../dist/images.js';

const focus = (pkg) => 'mCurrentFocus=Window{ab11e3f u0 ' + pkg + '/.MainActivity}';
const good = focus(app),
  other = focus(app + '.debug');
const signal = new AbortController().signal;

test('no capture output for wrong, unknown, ambiguous or changing foreground activity', async (t) => {
  const dir = await workspace(t);
  const opts = {
    serial: 'emulator-5554',
    packageName: app,
    type: 'phoneScreenshots',
    out: join(dir, 'shot.png'),
  };
  for (const states of [[other], ['mCurrentFocus=null'], [good + '\n' + other], [good, other], ['']]) {
    let screens = 0,
      i = 0;
    const reader = async (op) => {
      if (op === 'focus') return Buffer.from(states[i++]);
      screens++;
      return Buffer.from('secret screenshot');
    };
    await assert.rejects(capture(opts, signal, reader), (err) => {
      assert.equal(err.code, 'FOREGROUND_MISMATCH');
      assert.doesNotMatch(JSON.stringify(err), /secret|debug|MainActivity/);
      return true;
    });
    assert.equal(screens, states.length - 1);
    await assert.rejects(readFile(opts.out), { code: 'ENOENT' });
  }
  await assert.rejects(
    capture(opts, signal, async () => Buffer.from(good)),
    /did not return a PNG/,
  );
  await assert.rejects(capture({ ...opts, type: 'icon' }, signal), /screenshot image type/);
  await assert.rejects(capture({ ...opts, serial: '-a' }, signal), /serial/);
});

test(
  'device capture uses fixed adb calls and makes a publishable local screenshot without secrets',
  { skip: process.platform === 'win32' },
  async (t) => {
    const cwd = await workspace(t);
    const path = join(cwd, 'platform-tools');
    await mkdir(path);
    await png(join(cwd, 'screen.png'), 1080, 2160, 4);
    await writeFile(
      join(path, 'adb'),
      `#!/usr/bin/env node
const fs=require('node:fs');
if (process.env.GPCLI_ACCESS_TOKEN || process.env.GPCLI_STORE_PASSWORD || process.env.GOOGLE_APPLICATION_CREDENTIALS) process.exit(33);
const args=process.argv.slice(2).join(' ');
fs.appendFileSync('commands.txt',args+'\\n');
if (args==='-s emulator-5554 exec-out screencap -p') process.stdout.write(fs.readFileSync('screen.png'));
else if(args==='-s emulator-5554 shell dumpsys window displays') console.log("  ${good}");
else process.exit(34);
`,
      { mode: 0o700 },
    );
    const out = 'store/ko-KR/phoneScreenshots/01.png';
    const args = ['capture', '--package', app, '--serial', 'emulator-5554', '--out', out];
    const env = { ANDROID_HOME: cwd, GPCLI_STORE_PASSWORD: 'private', GPCLI_ACCESS_TOKEN: 'hidden' };
    const result = await cli(args, { cwd, env });
    assert.equal(result.width, 1080);
    assert.equal(result.height, 2160);
    assert.equal(result.type, 'phoneScreenshots');
    const { info } = await imageBytes(cwd, result.type, out);
    assert.equal(info.sha256, result.sha256);
    const calls = await readFile(join(cwd, 'commands.txt'), 'utf8');
    assert.deepEqual(calls.trim().split('\n'), [
      '-s emulator-5554 shell dumpsys window displays',
      '-s emulator-5554 exec-out screencap -p',
      '-s emulator-5554 shell dumpsys window displays',
    ]);
    const init = await cli(['init', '--package', app, '--metadata-only', '--assets', 'store'], { cwd });
    assert.deepEqual(init.manifest.listings['ko-KR'].images.phoneScreenshots, [out]);
    assert.equal((await cli(args, { cwd, env, code: 4 })).code, 'FILE_EXISTS');
    assert.equal(
      (await cli(args, { cwd, env: { ANDROID_HOME: join(cwd, 'unknown') }, code: 2 })).code,
      'ADB_MISSING',
    );
  },
);
