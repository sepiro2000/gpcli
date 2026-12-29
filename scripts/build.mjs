import { chmod, writeFile } from 'node:fs/promises';
import { schema } from '../dist/schema.js';

await chmod(new URL('../dist/cli.js', import.meta.url), 0o755);
for (const kind of ['manifest', 'brief']) {
  const path = new URL(`../dist/${kind}.schema.json`, import.meta.url);
  await writeFile(path, JSON.stringify(schema(kind), null, 2) + '\n');
}
