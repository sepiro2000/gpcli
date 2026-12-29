import { createHash } from 'node:crypto';
import { open, type FileHandle } from 'node:fs/promises';
import { resolve } from 'node:path';
import { check, CliError, EXIT } from './errors.js';
import { MiB, readBytes, sha256, verifyHash, type FileInfo } from './files.js';
import { PlayClient, retryable } from './transport.js';

export const chunkSize = 8 * MiB;

export async function uploadBytes<T>(
  client: PlayClient,
  path: string,
  mime: string,
  data: Buffer,
  query: Record<string, string> = {},
): Promise<T> {
  const params = new URLSearchParams({ ...query, uploadType: 'media' });
  const result = await client.request('POST', `/upload${path}?${params}`, {
    headers: { 'content-type': mime },
    body: new Uint8Array(data.buffer, data.byteOffset, data.byteLength) as Uint8Array<ArrayBuffer>,
  });
  return result.data as T;
}

function nextPosition(range: string | null) {
  if (range === null) return 0;
  const m = /^(?:bytes=)?0-(\d+)$/i.exec(range.trim());
  if (!m) throw new CliError('INVALID_RESPONSE', 'Unexpected resumable upload Range.', EXIT.api);
  return Number(m[1]) + 1;
}

async function chunk(handle: FileHandle, offset: number, size: number) {
  const buffer = new Uint8Array(size);
  let n = 0;
  while (n < size) {
    const read = await handle.read(buffer, n, size - n, offset + n);
    check(read.bytesRead, 'Short read during upload. Check the build file.');
    n += read.bytesRead;
  }
  return buffer;
}

async function resume(client: PlayClient, session: string, file: FileInfo, handle: FileHandle) {
  const hash = createHash('sha256');
  let offset = 0,
    failures = 0;
  while (offset < file.size) {
    const buffer = await chunk(handle, offset, Math.min(chunkSize, file.size - offset));
    const end = offset + buffer.length;
    if (end === file.size) verifyHash(hash.copy().update(buffer).digest('hex'), file.sha256, file.file);
    let result;
    let probe = false;
    // After an ambiguous PUT, ask the server what it has actually stored.
    // Re-sending the chunk directly can duplicate bytes after a partial acknowledgement.
    while (true) {
      try {
        const range = probe ? `bytes */${file.size}` : `bytes ${offset}-${end - 1}/${file.size}`;
        result = await client.request('PUT', session, {
          operation: probe ? 'query upload offset' : 'upload chunk',
          resumable: true,
          headers: { 'content-type': file.mime, 'content-range': range },
          body: probe ? new Uint8Array(0) : buffer,
        });
        break;
      } catch (error) {
        if (!retryable(error) || failures >= 4) throw error;
        await client.backoff(failures++);
        probe = true;
      }
    }
    if (result.status !== 308) {
      if (end !== file.size)
        throw new CliError('INVALID_RESPONSE', 'Upload ended before all bytes were sent.', EXIT.api);
      return result.data;
    }
    const position = nextPosition(result.headers.get('range'));
    if (position < offset || position > end || position === file.size)
      throw new CliError('INVALID_RESPONSE', 'Invalid server upload offset.', EXIT.api);
    if (position === offset) {
      if (failures >= 4)
        throw new CliError(
          'UPLOAD_STALLED',
          'Server did not advance the upload offset.',
          EXIT.transient,
        );
      await client.backoff(failures++);
      continue;
    }
    hash.update(buffer.subarray(0, position - offset));
    offset = position;
    failures = 0;
  }
  throw new CliError('INVALID_RESPONSE', 'Missing upload result.', EXIT.api);
}

export async function uploadFile<T>(
  client: PlayClient,
  path: string,
  root: string,
  file: FileInfo,
): Promise<T> {
  const local = resolve(root, file.file);
  if (file.size <= chunkSize) {
    const data = await readBytes(local, chunkSize);
    verifyHash(sha256(data), file.sha256, file.file);
    return uploadBytes<T>(client, path, file.mime, data);
  }
  const handle = await open(local, 'r');
  try {
    check((await handle.stat()).size === file.size, 'File size changed after planning.', file.file);
    const init = await client.request('POST', `/upload${path}?uploadType=resumable`, {
      headers: { 'x-upload-content-type': file.mime, 'x-upload-content-length': String(file.size) },
    });
    const session = init.headers.get('location');
    if (!session || !URL.canParse(session))
      throw new CliError('INVALID_RESPONSE', 'Missing resumable upload session.', EXIT.api);
    return (await resume(client, session, file, handle)) as T;
  } finally {
    await handle.close();
  }
}
