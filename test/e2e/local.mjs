// Test-only preload. The distributed CLI has no custom endpoint flag.
import { strict as assert } from 'node:assert';
const base = new URL(process.env.TEST_API);
assert.equal(base.hostname, '127.0.0.1');
const original = globalThis.fetch;
globalThis.fetch = (input, init) => {
  const url = new URL(input);
  assert.ok(
    [
      'https://androidpublisher.googleapis.com',
      'https://serviceusage.googleapis.com',
      'https://iam.googleapis.com',
      'https://cloudresourcemanager.googleapis.com',
    ].includes(url.origin),
  );
  assert.equal(init.redirect, 'manual');
  return original(new URL(url.pathname + url.search, base), {
    ...init,
    headers: { ...init.headers, 'x-test-host': url.hostname },
  });
};
