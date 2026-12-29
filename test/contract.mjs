// Optional contract check against a developer-supplied official Discovery
// document. The normal test suite is entirely local and has no Google dependency.
import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';

function compile(spec) {
  assert.equal(spec.name, 'androidpublisher');
  assert.equal(spec.version, 'v3');
  const endpoints = [];
  function collect(resource) {
    for (const method of Object.values(resource.methods ?? {})) {
      const route = method.flatPath ?? method.path;
      const parts = route.split(/(\{[^{}]+\})/);
      const keys = [];
      const pattern = parts
        .map((s) => {
          if (s.startsWith('{')) {
            keys.push(s.slice(1, -1));
            return '([^/]+)';
          }
          return s;
        })
        .join('');
      endpoints.push({ method, keys, pattern: new RegExp('^/' + pattern + '$') });
    }
    for (const sub of Object.values(resource.resources ?? {})) collect(sub);
  }
  collect(spec);
  function verify(value, field, key) {
    if (field.$ref) return verify(value, spec.schemas[field.$ref], key);
    assert.ok(!field.readOnly, key + ' must not be supplied');
    if (field.enum) assert.ok(field.enum.includes(value), key + ' is outside documented values');
    if (field.type === 'array') {
      assert.ok(Array.isArray(value), key);
      for (const item of value) verify(item, field.items, key + '[]');
    } else if (field.type === 'object') {
      assert.ok(value && typeof value === 'object' && !Array.isArray(value), key);
      for (const [k, v] of Object.entries(value)) {
        assert.ok(Object.hasOwn(field.properties, k), 'Unexpected request field ' + key + '.' + k);
        verify(v, field.properties[k], key + '.' + k);
      }
    } else if (field.type === 'integer') {
      assert.ok(Number.isInteger(value) || /^\d+$/.test(value), key);
    } else if (field.type === 'boolean') {
      assert.ok([true, false, 'true', 'false'].includes(value), key);
    } else assert.equal(typeof value, field.type, key);
  }
  return ({ method, path, query, body, type }) => {
    const media = path.startsWith('/upload/');
    const clean = media ? path.slice('/upload'.length) : path;
    const match = endpoints.find((e) => method === e.method.httpMethod && e.pattern.test(clean));
    assert.ok(match, 'Missing Discovery endpoint ' + method + ' ' + path);
    const m = match.method;
    const parts = match.pattern.exec(clean).slice(1);
    for (const [i, k] of match.keys.entries()) {
      if (m.parameters?.[k]) verify(parts[i], m.parameters[k], m.id + '.' + k);
    }
    for (const [key, value] of Object.entries(query ?? {})) {
      const param = m.parameters?.[key] ?? spec.parameters?.[key];
      assert.ok(param && param.location === 'query', m.id + ' missing query parameter ' + key);
      verify(value, param, m.id + '.' + key);
    }
    if (media) {
      assert.ok(m.supportsMediaUpload, m.id + ' is not an upload method');
      assert.ok(
        m.mediaUpload.accept.includes(type) || m.mediaUpload.accept.includes(type.split('/')[0] + '/*'),
        m.id + ' media type',
      );
      assert.ok(body.length <= Number(m.mediaUpload.maxSize));
    } else if (m.request) verify(body, m.request, m.id);
    else assert.ok(!body?.length, m.id + ' unexpected request body');
  };
}
export const verifyRequest = process.env.GPCLI_TEST_DISCOVERY
  ? compile(JSON.parse(readFileSync(process.env.GPCLI_TEST_DISCOVERY, 'utf8')))
  : () => {};
