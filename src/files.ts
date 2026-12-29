import { createHash } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { lstat, readFile, stat, writeFile } from 'node:fs/promises';
import { dirname, resolve } from 'node:path';
import { check, CliError, conflict, EXIT } from './errors.js';

export const MiB = 1024 * 1024;
export const sha256 = (data: string | Uint8Array) => createHash('sha256').update(data).digest('hex');

export function canonical(value: unknown): string {
  return JSON.stringify(value, (_, v) =>
    v && typeof v === 'object' && !Array.isArray(v)
      ? Object.fromEntries(
          Object.keys(v)
            .sort()
            .map((key) => [key, v[key]]),
        )
      : v,
  );
}
export const digest = (value: unknown) => sha256(canonical(value));

export async function sizeOf(path: string, maxBytes: number): Promise<number> {
  const info = await stat(path);
  check(info.isFile(), 'Expected a regular file.', path);
  check(info.size > 0 && info.size <= maxBytes, `File must be between 1 and ${maxBytes} bytes.`, path);
  return info.size;
}

export async function readBytes(path: string, maxBytes: number): Promise<Buffer> {
  const size = await sizeOf(path, maxBytes);
  const bytes = await readFile(path);
  check(bytes.length === size, 'File size changed during read.', path);
  return bytes;
}

export async function readText(path: string, maxBytes = 2 * MiB): Promise<string> {
  let bytes: Buffer;
  if (path === '-') {
    check(!process.stdin.isTTY, 'Provide input on stdin for "-".');
    const chunks: Buffer[] = [];
    let size = 0;
    for await (const chunk of process.stdin) {
      size += chunk.length;
      check(size <= maxBytes, 'Standard input is too large.');
      chunks.push(chunk);
    }
    bytes = Buffer.concat(chunks);
  } else bytes = await readBytes(path, maxBytes);
  try {
    const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    check(!text.includes('\0'), 'Unexpected NUL character.', path);
    return text;
  } catch {
    throw new CliError(
      'ENCODING',
      'Expected a UTF-8 text file without NUL characters.',
      EXIT.input,
      undefined,
      { path },
    );
  }
}

export async function readJson(path: string): Promise<unknown> {
  const raw = await readText(path);
  try {
    return JSON.parse(raw);
  } catch {
    throw new CliError('INVALID_JSON', 'Expected a valid UTF-8 JSON document.', EXIT.input, undefined, {
      path,
    });
  }
}

export const baseDir = (file: string) => (file === '-' ? process.cwd() : dirname(resolve(file)));

export async function checkNewFile(path: string) {
  try {
    await lstat(path);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === 'ENOENT') {
      check((await stat(dirname(resolve(path)))).isDirectory(), 'Expected an output directory.', path);
      return;
    }
    throw error;
  }
  conflict('FILE_EXISTS', 'Output already exists.', 'Choose a new path.', { path });
}

export async function writeNewJson(path: string, input: unknown) {
  try {
    await writeFile(path, JSON.stringify(input, null, 2) + '\n', { flag: 'wx', mode: 0o600 });
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === 'EEXIST')
      conflict(
        'FILE_EXISTS',
        'Output already exists.',
        'Choose a new path. gpcli never overwrites an existing manifest.',
        { path },
      );
    throw error;
  }
}

export type FileInfo = { file: string; size: number; sha256: string; mime: string };

export async function fingerprint(
  root: string,
  file: string,
  maxBytes: number,
  mime = 'application/octet-stream',
): Promise<FileInfo> {
  const path = resolve(root, file);
  const size = await sizeOf(path, maxBytes);
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(path)) hash.update(chunk);
  return { file, size, mime, sha256: hash.digest('hex') };
}

export function verifyHash(actual: string, expected: string, file: string) {
  if (actual.toLowerCase() !== expected.toLowerCase())
    conflict(
      'HASH_MISMATCH',
      'File content does not match the plan.',
      'Re-run plan and inspect the source file.',
      { file },
    );
}

export function pin(actual: string, expected?: string, field = 'planId') {
  if (expected !== undefined && actual !== expected)
    conflict(
      'PLAN_CHANGED',
      'The plan has changed since preview.',
      'Review the latest plan or diff before retrying.',
      { [field]: actual },
    );
}
