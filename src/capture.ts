import { execFile } from 'node:child_process';
import { mkdir, writeFile } from 'node:fs/promises';
import { dirname, extname, resolve } from 'node:path';
import { promisify } from 'node:util';
import { check, CliError, conflict, EXIT } from './errors.js';
import { MiB } from './files.js';
import { imageFromBytes } from './images.js';
import { isScreenshot, type ImageType } from './schema.js';

type CaptureOptions = { packageName: string; serial: string; out: string; type: ImageType };
type ReadDevice = (op: 'focus' | 'capture') => Promise<Buffer>;

function device(serial: string, signal: AbortSignal): ReadDevice {
  const sdk = process.env.ANDROID_HOME || process.env.ANDROID_SDK_ROOT;
  const adb = sdk ? resolve(sdk, 'platform-tools', 'adb') : 'adb';
  const env: NodeJS.ProcessEnv = {};
  for (const key of ['HOME', 'USERPROFILE', 'PATH', 'SystemRoot', 'TMPDIR', 'TEMP', 'TMP', 'LANG']) {
    if (process.env[key]) env[key] = process.env[key];
  }
  return async (op) => {
    const args =
      op === 'focus' ? ['shell', 'dumpsys', 'window', 'displays'] : ['exec-out', 'screencap', '-p'];
    try {
      const work = promisify(execFile)(adb, ['-s', serial, ...args], {
        encoding: 'buffer',
        shell: false,
        windowsHide: true,
        signal,
        env,
        timeout: 30000,
        maxBuffer: (op === 'focus' ? 8 : 64) * MiB,
      });
      work.child.stdin?.end();
      return (await work).stdout;
    } catch (err) {
      if (signal.aborted) throw new CliError('INTERRUPTED', 'Capture interrupted.', EXIT.interrupted);
      if ((err as NodeJS.ErrnoException).code === 'ENOENT') {
        throw new CliError(
          'ADB_MISSING',
          'Could not find adb.',
          EXIT.input,
          'Install Android SDK Platform Tools and set ANDROID_HOME or PATH.',
        );
      }
      // dumpsys and the raw screen can include private information. Never echo them.
      throw new CliError(
        'ADB_FAILED',
        'Could not read the test device.',
        EXIT.input,
        'Verify the serial with adb devices and confirm Android debugging authorization.',
        { step: op },
      );
    }
  };
}

function checkFocus(data: Buffer, expected: string) {
  const focus = [...data.toString('utf8').matchAll(/\bmCurrentFocus=([^\n\r]+)/g)];
  // Require a single, unambiguous foreground activity. Stop on notifications,
  // secondary displays, system dialogs, and unknown dumpsys formats.
  const pkg = /^\s*Window\{\S+\s+u\d+\s+([a-zA-Z0-9_.]+)\//.exec(focus[0]?.[1] ?? '')?.[1];
  if (focus.length !== 1 || pkg !== expected) {
    conflict(
      'FOREGROUND_MISMATCH',
      'Could not verify that the requested app alone is in focus.',
      'Use a single-display test device, dismiss overlays and bring the intended activity to the foreground.',
    );
  }
}

export async function capture(
  opts: CaptureOptions,
  signal: AbortSignal,
  read = device(opts.serial, signal),
) {
  const { packageName, serial, type, out } = opts;
  check(/^[\w.][\w.:-]{0,254}$/.test(serial), 'Specify one adb serial, e.g. emulator-5554.');
  check(isScreenshot(type), 'Choose a screenshot image type.');
  const ext = extname(out).toLowerCase();
  check(['.png', '.jpeg', '.jpg'].includes(ext), 'Use a PNG or JPEG output path.', out);
  checkFocus(await read('focus'), packageName);
  const raw = await read('capture');
  checkFocus(await read('focus'), packageName);
  check(
    raw.subarray(0, 8).equals(Buffer.from('89504e470d0a1a0a', 'hex')),
    'adb did not return a PNG screenshot.',
  );
  const { info, bytes } = await imageFromBytes(raw, type, { file: out, prepare: true });
  check(
    (ext === '.png') === (info.mime === 'image/png'),
    'Use the file extension for ' + info.mime + '.',
    out,
  );
  if (signal.aborted) throw new CliError('INTERRUPTED', 'Capture interrupted.', EXIT.interrupted);
  await mkdir(dirname(resolve(out)), { mode: 0o700, recursive: true });
  try {
    await writeFile(out, bytes, { flag: 'wx', mode: 0o600 });
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === 'EEXIST')
      conflict('FILE_EXISTS', 'Screenshot output already exists.', 'Choose a new --out file.');
    throw error;
  }
  const { file, sha256, mime, size, width, height } = info;
  return {
    packageName,
    type,
    file,
    sha256,
    mime,
    size,
    width,
    height,
    warnings: [
      'Review the capture locally for personal data, overlays, test content and blank or protected screens before uploading.',
    ],
  };
}
