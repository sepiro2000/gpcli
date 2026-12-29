import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { mkdtemp, rm, mkdir, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import sharp from 'sharp';

export const project = dirname(dirname(fileURLToPath(import.meta.url)));
export const fixture = (name) => join(project, 'test', 'fixtures', name);
export const app = 'dev.gpcli.verification';
export const artifact = fixture('test.aab');
export const base = { schemaVersion: 1, packageName: app };
export const brief = {
  'ko-KR': {
    title: '산책 일지',
    summary: '오늘 걸은 길과 떠오른 생각을 기록해 보세요.',
    features: ['기록을 날짜별로 찾아보세요.', { name: '메모', benefit: '산책마다 짧은 글을 남기세요.' }],
    changes: ['날짜를 선택해 기록을 찾을 수 있어요.'],
  },
  'en-US': {
    title: 'My walking journal',
    summary: 'Keep your walks in a personal journal.',
    features: ['Browse by date.'],
  },
};

export async function workspace(t) {
  const dir = await mkdtemp(join(tmpdir(), 'gpcli-test-'));
  t.after(() => rm(dir, { force: true, recursive: true }));
  return dir;
}
export async function json(path, data) {
  await writeFile(path, JSON.stringify(data));
}
export async function png(path, width = 512, height = 512, channels = 4, background = '#294b68') {
  await mkdir(dirname(path), { recursive: true });
  await sharp({ create: { width, height, channels, background } }).png().toFile(path);
}
export async function assets(dir) {
  const folder = join(dir, 'store/ko-KR');
  await png(join(folder, 'icon.png'));
  await png(join(folder, 'featureGraphic.png'), 1024, 500, 3);
  await png(join(folder, 'phoneScreenshots/10.png'), 720, 1440, 3, '#a99');
  await png(join(folder, 'phoneScreenshots/2.png'), 720, 1440, 3, '#619');
  await json(join(dir, 'brief.json'), brief);
}

export async function cli(args, { cwd = project, stdin, code = 0, api, env = {} } = {}) {
  const preload = api ? ['--import', resolve(project, 'test/e2e/local.mjs')] : [];
  const op = promisify(execFile)(
    process.execPath,
    [...preload, resolve(project, 'dist/cli.js'), ...args],
    {
      cwd,
      timeout: 20000,
      maxBuffer: 8 * 1024 * 1024,
      env: {
        ...process.env,
        GOOGLE_APPLICATION_CREDENTIALS: resolve(cwd, 'no-credentials.json'),
        GPCLI_ACCESS_TOKEN: api ? 'mock-bearer-credential' : '',
        ...env,
        ...(api ? { TEST_API: api } : {}),
      },
    },
  );
  op.child.stdin.end(stdin);
  const result = await op.catch((e) => e);
  const out = result.stdout;
  assert.equal(result.code ?? 0, code, JSON.stringify({ args, out, stderr: result.stderr }));
  assert.ok(!out.includes('mock-bearer-credential'));
  assert.ok(!out.includes('mock-cloud-credential'));
  const parsed = JSON.parse(out);
  assert.equal(parsed.ok, code === 0, out);
  assert.equal(parsed.schemaVersion, 1);
  if (!args.includes('--pretty')) assert.equal(out.trim().split('\n').length, 1);
  return code === 0 ? parsed.data : parsed.error;
}
