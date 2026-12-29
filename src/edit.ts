import { open, unlink } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { asError, CliError, conflict, EXIT } from './errors.js';
import { sha256 } from './files.js';
import { api, PlayClient, segment, uncertain } from './transport.js';

async function lock(packageName: string) {
  const key = sha256(packageName).slice(0, 24);
  const path = join(tmpdir(), `gpcli-${process.getuid?.() ?? 'user'}-${key}.lock`);
  try {
    const handle = await open(path, 'wx', 0o600);
    try {
      await handle.writeFile(String(process.pid));
    } finally {
      await handle.close();
    }
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === 'EEXIST')
      conflict(
        'EDIT_BUSY',
        'Another local edit may be active.',
        'Serialize edits. For a stale lock, verify its PID is no longer running before removing it.',
        { path },
      );
    throw error;
  }
  return async () => unlink(path);
}

export class Edit {
  readonly path: string;
  state: 'open' | 'committed' | 'unknown' | 'discarded' = 'open';
  constructor(
    readonly client: PlayClient,
    readonly packageName: string,
    readonly id: string,
  ) {
    this.path = `${api}/${segment(packageName)}/edits/${segment(id)}`;
  }
  async get<T>(resource: string) {
    return this.client.json<T>('GET', this.path + '/' + resource);
  }
  async write(method: 'POST' | 'PUT' | 'PATCH' | 'DELETE', resource: string, data?: unknown) {
    await this.client.json(method, this.path + '/' + resource, data);
  }
  async validate() {
    const result = await this.client.json<{ id?: string }>('POST', this.path + ':validate');
    if (result?.id !== this.id)
      throw new CliError(
        'INVALID_RESPONSE',
        'Google did not confirm validation for this edit.',
        EXIT.api,
      );
  }
  async commit(review: 'submit' | 'defer') {
    try {
      const result = await this.client
        .json<{ id?: string }>('POST', this.path + ':commit', undefined, {
          changesInReviewBehavior: 'ERROR_IF_IN_REVIEW',
          ...(review === 'defer' ? { changesNotSentForReview: 'true' } : {}),
        })
        .catch((e) => uncertain(e, 'edits.commit'));
      if (result?.id !== this.id)
        uncertain(
          new CliError('INVALID_RESPONSE', 'Missing or unexpected commit ID.', EXIT.api),
          'edits.commit',
        );
      this.state = 'committed';
    } catch (e) {
      if (e instanceof CliError && e.exitCode === EXIT.uncertain) this.state = 'unknown';
      throw e;
    }
  }
  async discard() {
    try {
      await this.client.json('DELETE', this.path);
    } catch (error) {
      if (!(error instanceof CliError && error.code === 'NOT_FOUND')) throw error;
    }
    this.state = 'discarded';
  }
}

// Even reads of listings require a new edit, invalidating another open edit
// for the same principal. Serialize locally, and always dispose of the edit.
export async function withEdit<T>(
  client: PlayClient,
  packageName: string,
  run: (edit: Edit) => Promise<T>,
): Promise<T> {
  const unlock = await lock(packageName);
  let edit: Edit | undefined;
  let failure: CliError | undefined;
  try {
    const opened = await client.json<{ id?: string }>(
      'POST',
      `${api}/${segment(packageName)}/edits`,
      {},
    );
    if (typeof opened?.id !== 'string' || !opened.id)
      throw new CliError('INVALID_RESPONSE', 'Google did not return an edit ID.', EXIT.api);
    edit = new Edit(client, packageName, opened.id);
    return await run(edit);
  } catch (error) {
    failure = asError(error);
    if (edit) failure.details = { ...failure.details, editId: edit.id, editState: edit.state };
    throw failure;
  } finally {
    try {
      if (edit?.state === 'open') {
        try {
          await edit.discard();
          if (failure) failure.details = { ...failure.details, editState: 'discarded' };
        } catch (error) {
          const cleanup = asError(error);
          if (failure) failure.details = { ...failure.details, cleanup: cleanup.code };
          else
            throw new CliError(
              'CLEANUP_FAILED',
              'Could not discard the temporary edit.',
              EXIT.api,
              'No commit was requested. Check permissions or wait for edit expiration.',
              { editId: edit.id, cause: cleanup.code },
            );
        }
      }
    } finally {
      try {
        await unlock();
      } catch {
        if (!failure)
          throw new CliError(
            'LOCK_CLEANUP',
            'Local lock cleanup failed.',
            EXIT.conflict,
            'Check the edit state and lock before retrying.',
            { editState: edit?.state },
          );
      }
    }
  }
}
