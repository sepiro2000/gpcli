import { execFile } from 'node:child_process';
import { constants } from 'node:fs';
import { chmod, copyFile, link, mkdtemp, rm } from 'node:fs/promises';
import { delimiter, dirname, extname, join, resolve } from 'node:path';
import { promisify } from 'node:util';
import { inspectArtifact } from './android.js';
import { check, CliError, conflict, EXIT } from './errors.js';
import { checkNewFile, MiB, sizeOf, verifyHash } from './files.js';

type SignOptions = {
  artifact: string;
  out: string;
  keystore: string;
  alias: string;
  packageName?: string;
  expected?: string;
};
type Tool = 'jarsigner' | 'zipalign' | 'apksigner';

function interrupted(signal: AbortSignal) {
  if (signal.aborted) throw new CliError('INTERRUPTED', 'Local signing interrupted.', EXIT.interrupted);
}

async function runTool(tool: Tool, args: string[], cwd: string, signal: AbortSignal, signing = false) {
  const jdk = process.env.JAVA_HOME;
  const sdk = process.env.GPCLI_BUILD_TOOLS;
  const env: NodeJS.ProcessEnv = {};
  // Do not pass Google credentials or JVM option overrides to external tools.
  for (const name of [
    'PATH',
    'JAVA_HOME',
    'HOME',
    'SystemRoot',
    'TMPDIR',
    'TEMP',
    'TMP',
    'LANG',
    'LC_ALL',
  ]) {
    if (process.env[name]) env[name] = process.env[name];
  }
  if (jdk) env.PATH = [resolve(jdk, 'bin'), env.PATH].filter(Boolean).join(delimiter);
  if (signing) {
    env.GPCLI_STORE_PASSWORD = process.env.GPCLI_STORE_PASSWORD;
    env.GPCLI_KEY_PASSWORD = process.env.GPCLI_KEY_PASSWORD || env.GPCLI_STORE_PASSWORD;
  }
  const java = (name: string) => (jdk ? resolve(jdk, 'bin', name) : name);
  let exe: string = tool;
  if (tool === 'jarsigner') exe = java('jarsigner');
  if (sdk && tool === 'zipalign') exe = resolve(sdk, 'zipalign');
  if (sdk && tool === 'apksigner') {
    exe = java('java');
    args = ['-jar', resolve(sdk, 'lib', 'apksigner.jar'), ...args];
  }
  interrupted(signal);
  try {
    const work = promisify(execFile)(exe, args, {
      env,
      cwd,
      signal,
      timeout: 300000,
      windowsHide: true,
      shell: false,
      encoding: 'utf8',
    });
    work.child.stdin?.end();
    return (await work).stdout;
  } catch (error) {
    interrupted(signal);
    // Errors from execFile contain argv, command output and possibly sensitive paths.
    if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
      throw new CliError(
        'SIGNING_TOOL_MISSING',
        'Missing tool for ' + tool + '.',
        EXIT.input,
        'Set JAVA_HOME to a JDK. For APKs set GPCLI_BUILD_TOOLS to a recent Android Build Tools directory.',
      );
    }
    throw new CliError(
      'SIGNING_FAILED',
      tool + ' could not ' + (signing ? 'sign' : 'process') + ' this build.',
      EXIT.input,
      'Check the installed tools, input format, upload key alias and secret environment variables.',
    );
  }
}

export async function sign(opts: SignOptions, signal: AbortSignal) {
  const source = resolve(opts.artifact);
  const target = resolve(opts.out);
  const keystore = resolve(opts.keystore);
  const ext = extname(source).toLowerCase();
  check(
    ['.aab', '.apk'].includes(ext) && extname(target).toLowerCase() === ext,
    'Input and output must have the same .aab or .apk extension.',
  );
  check(!opts.alias.startsWith('-') && !/[\p{Cc}]/u.test(opts.alias), 'Invalid key alias.');
  await checkNewFile(target);

  await sizeOf(source, (ext === '.apk' ? 10 : 50) * 1024 * MiB);
  const dir = await mkdtemp(join(dirname(target), '.gpcli-sign-'));
  try {
    // Work on an immutable snapshot even if a build job rewrites the original.
    const input = join(dir, 'input' + ext);
    const output = join(dir, 'signed' + ext);
    await copyFile(source, input, constants.COPYFILE_FICLONE);
    const before = await inspectArtifact(dir, 'input' + ext, {
      inspectOnly: true,
      packageName: opts.packageName,
    });
    check(
      !before.signingMarker,
      'Artifact is already signed. Supply an unsigned release build.',
      opts.artifact,
    );
    check(!before.debuggable, 'Refusing to sign a debuggable build.', opts.artifact);
    if (opts.expected) verifyHash(before.sha256, opts.expected, opts.artifact);
    await sizeOf(keystore, 64 * MiB);
    check(process.env.GPCLI_STORE_PASSWORD, 'Provide GPCLI_STORE_PASSWORD through the environment.');
    const run = (tool: Tool, args: string[], signing = false) =>
      runTool(tool, args, dir, signal, signing);

    if (ext === '.aab') {
      await run(
        'jarsigner',
        [
          '-keystore',
          keystore,
          '-storepass:env',
          'GPCLI_STORE_PASSWORD',
          '-keypass:env',
          'GPCLI_KEY_PASSWORD',
          '-signedjar',
          output,
          input,
          opts.alias,
        ],
        true,
      );
      // jarsigner may exit zero on an unsigned JAR. Check its verdict as well as the signature entries.
      const verdict = await run('jarsigner', [
        '-J-Duser.language=en',
        '-J-Duser.country=US',
        '-verify',
        output,
      ]);
      check(/^jar verified\.\s*$/m.test(verdict), 'jarsigner could not verify the signed bundle.');
    } else {
      const aligned = join(dir, 'aligned.apk');
      await run('zipalign', ['-P', '16', '4', input, aligned]);
      await run(
        'apksigner',
        [
          'sign',
          '--ks',
          keystore,
          '--ks-key-alias',
          opts.alias,
          '--ks-pass',
          'env:GPCLI_STORE_PASSWORD',
          '--key-pass',
          'env:GPCLI_KEY_PASSWORD',
          '--out',
          output,
          aligned,
        ],
        true,
      );
      await run('apksigner', ['verify', output]);
      await run('zipalign', ['-c', '-P', '16', '4', output]);
    }
    const after = await inspectArtifact(dir, 'signed' + ext, { packageName: before.packageName });
    check(before.versionCode === after.versionCode, 'Signing unexpectedly changed the version code.');
    await chmod(output, 0o600);
    interrupted(signal);
    try {
      // A same-volume hard link publishes the completed file without overwriting a concurrent writer.
      await link(output, target);
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === 'EEXIST')
        conflict('FILE_EXISTS', 'Signing output already exists.', 'Choose a new --out path.');
      throw err;
    }
    return {
      ...after,
      file: opts.out,
      sourceSha256: before.sha256,
      verifiedBy: ext === '.aab' ? 'jarsigner' : 'apksigner',
    };
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}
