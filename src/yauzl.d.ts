// yauzl 3 ships promise and iterator APIs that @types/yauzl 2 does not yet describe.
import 'yauzl';
import type { Readable } from 'node:stream';
declare module 'yauzl' {
  export function openPromise(path: string, options?: Options): Promise<ZipFile>;
  interface ZipFile {
    eachEntry(): AsyncIterableIterator<Entry>;
    openReadStreamPromise(entry: Entry): Promise<Readable>;
  }
}
