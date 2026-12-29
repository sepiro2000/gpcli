import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { once } from 'node:events';
import { sha256 } from '../../dist/files.js';
import { app } from '../helpers.mjs';
import { verifyRequest } from '../contract.mjs';

export async function server(t) {
  const store = {
    tracks: {
      internal: { track: 'internal' },
      beta: { track: 'beta' },
      production: { track: 'production', releases: [{ versionCodes: ['123'], status: 'completed' }] },
    },
    listings: {
      'ko-KR': {
        language: 'ko-KR',
        title: '기존 앱',
        shortDescription: '기존 설명',
        fullDescription: '기존 설명입니다.',
        video: 'https://youtu.be/12345678901',
      },
    },
    details: { defaultLanguage: 'en-US', contactWebsite: 'https://example.org' },
    testers: {},
    bundles: [],
    apks: [],
    images: {},
  };
  const data = { store, edits: new Map(), requests: [], seq: 0, errors: [] };
  const srv = createServer(async (req, res) => {
    try {
      const bytes = [];
      for await (const chunk of req) bytes.push(chunk);
      const payload = Buffer.concat(bytes);
      const url = new URL(req.url, 'http://localhost/');
      const method = req.method;
      const type = req.headers['content-type'];
      const body = type?.startsWith('application/json') ? JSON.parse(payload.toString()) : payload;
      const query = Object.fromEntries(url.searchParams);
      const path = decodeURIComponent(url.pathname);
      const entry = { method, path, query, type, body };
      data.requests.push(entry);
      assert.equal(req.headers.authorization, 'Bearer mock-bearer-credential');
      const send = (body = {}, code = 200) => {
        res.writeHead(code, { 'content-type': 'application/json' });
        res.end(JSON.stringify(body));
      };
      const missing = () => send({ error: { message: 'not found' } }, 404);
      if (query.upload_id) {
        assert.equal(method, 'PUT');
        const { session } = data;
        assert.equal(path, session.path);
        assert.equal(query.upload_id, 'fixture-session');
        const range = req.headers['content-range'];
        assert.equal(Number(req.headers['content-length']), payload.length);
        if (range === 'bytes */' + session.size) {
          assert.equal(payload.length, 0);
          session.probes++;
        } else {
          assert.equal(
            range,
            `bytes ${session.bytes.length}-${session.bytes.length + payload.length - 1}/${session.size}`,
          );
          if (!session.probes) {
            session.bytes = payload.subarray(0, 4001);
            return send({ error: { message: 'temporary interruption' } }, 503);
          }
          session.bytes = Buffer.concat([session.bytes, payload]);
        }
        if (session.bytes.length < session.size) {
          res.writeHead(308, { Range: 'bytes=0-' + (session.bytes.length - 1) });
          res.end();
          return;
        }
        assert.equal(session.bytes.length, session.size);
        assert.ok(path.endsWith('/deobfuscationFiles/nativeCode'));
        return send({ deobfuscationFile: { symbolType: 'nativeCode' } }, 201);
      }
      if (query.uploadType === 'resumable') {
        const mime = req.headers['x-upload-content-type'];
        const size = Number(req.headers['x-upload-content-length']);
        assert.ok(size > 8 * 1024 * 1024);
        assert.equal(payload.length, 0);
        verifyRequest({ ...entry, type: mime, body: { length: size } });
        data.session = { path, bytes: Buffer.alloc(0), probes: 0, size };
        res.writeHead(200, {
          Location: 'https://androidpublisher.googleapis.com' + path + '?upload_id=fixture-session',
        });
        res.end();
        return;
      }
      verifyRequest(entry);
      const fail = data.fail?.(entry);
      if (fail)
        return send(
          { error: { message: fail.message, details: [{ reason: fail.reason }] } },
          fail.status,
        );
      const base = '/androidpublisher/v3/applications';
      const prefix = base + '/' + app;
      if (path === prefix + '/dataSafety' && method === 'POST') {
        assert.equal(typeof body.safetyLabels, 'string');
        data.safety = body.safetyLabels;
        return send();
      }
      if (path.startsWith('/upload' + base + '/internalappsharing/' + app + '/artifacts/')) {
        assert.equal(method, 'POST');
        assert.equal(query.uploadType, 'media');
        return send({
          downloadUrl: 'https://play.google.com/apps/test/fixture',
          sha256: sha256(payload),
          certificateFingerprint: 'abc',
        });
      }
      if (path.startsWith(prefix + '/tracks/') && path.endsWith('/releases') && method === 'GET') {
        const track = path.slice(prefix.length + 8, -9);
        const active = store.tracks[track];
        if (!active) return missing();
        return send({
          releases: (active.releases ?? []).map((r) => ({
            track,
            releaseLifecycleState: 'RELEASE_LIFECYCLE_STATE_IN_REVIEW',
            activeArtifacts: r.versionCodes.map((code) => ({ versionCode: Number(code) })),
          })),
        });
      }
      if (path === prefix + '/edits' && method === 'POST') {
        assert.deepEqual(body, {});
        const id = String(++data.seq);
        data.edits.set(id, { draft: structuredClone(store), validated: false });
        return send({ id });
      }
      const media = path.startsWith('/upload/');
      const clean = media ? path.slice('/upload'.length) : path;
      assert.ok(clean.startsWith(prefix + '/edits/'), path);
      const [, id, resource] = /^(\d+)(.*)$/.exec(clean.slice(prefix.length + 7));
      const edit = data.edits.get(id);
      if (!edit) return missing();
      const { draft } = edit;
      if (method === 'DELETE' && !resource) {
        data.edits.delete(id);
        res.writeHead(204);
        res.end();
        return;
      }
      if (resource === ':validate' && method === 'POST') {
        edit.validated = true;
        return send({ id });
      }
      if (resource === ':commit' && method === 'POST') {
        assert.ok(edit.validated, 'must validate before commit');
        assert.equal(query.changesInReviewBehavior, 'ERROR_IF_IN_REVIEW');
        Object.assign(store, draft);
        data.edits.delete(id);
        return send({ id });
      }
      const [, item, key, sub, more] = resource.split('/');
      if (media) {
        assert.equal(method, 'POST');
        assert.equal(query.uploadType, 'media');
        assert.ok(payload.length > 0);
        const hash = sha256(payload);
        if (key && sub === 'deobfuscationFiles' && item === 'apks') {
          assert.equal(key, '2345');
          assert.ok(['nativeCode', 'proguard'].includes(more));
          return send({ deobfuscationFile: { symbolType: more } });
        }
        if (item === 'bundles' || item === 'apks') {
          assert.equal(
            type,
            item === 'bundles' ? 'application/octet-stream' : 'application/vnd.android.package-archive',
          );
          const binary = {
            versionCode: 2345,
            ...(item === 'apks' ? { binary: { sha256: hash } } : { sha256: hash }),
          };
          draft[item].push(binary);
          return send(binary);
        }
        if (item === 'listings') {
          assert.ok(draft.listings[key]);
          assert.match(type, /^image\/(png|jpeg)$/);
          assert.ok(sub);
          const images = (draft.images[resource] ??= []);
          const image = {
            id: String(images.length + 1),
            sha256: hash,
            aiGeneratedState: query.aiGeneratedState,
          };
          images.push(image);
          return send({ image });
        }
      }
      if (sub && item === 'listings') {
        const images = draft.images[resource] ?? [];
        if (method === 'GET') return send({ images });
        if (method === 'DELETE') {
          delete draft.images[resource];
          return send({ deleted: images });
        }
      }
      if (item === 'details') {
        if (method === 'PATCH') Object.assign(draft.details, body);
        else assert.equal(method, 'GET');
        return send(draft.details);
      }
      if (method === 'GET') {
        if (item === 'countryAvailability') return send({ countries: [{ countryCode: 'KR' }] });
        if (item === 'testers') return send(draft.testers[key] ?? {});
        if (key) return draft[item][key] ? send(draft[item][key]) : missing();
        return send({ [item]: Object.values(draft[item]) });
      }
      if (method === 'POST' && item === 'tracks' && !key) {
        assert.equal(body.type, 'CLOSED_TESTING');
        assert.ok(['DEFAULT', 'WEAR', 'AUTOMOTIVE'].includes(body.formFactor));
        draft.tracks[body.track] = { track: body.track };
        return send(draft.tracks[body.track]);
      }
      if (['PUT', 'PATCH'].includes(method) && ['tracks', 'listings', 'testers'].includes(item)) {
        if (item === 'tracks') {
          assert.equal(key, body.track);
          assert.ok(draft.tracks[key]);
          assert.ok(body.releases[0].versionCodes.every((c) => typeof c === 'string'));
        }
        if (item === 'listings') assert.equal(key, body.language);
        draft[item][key] = method === 'PATCH' ? { ...draft[item][key], ...body } : body;
        return send(draft[item][key]);
      }
      assert.fail('Unhandled ' + method + ' ' + path);
    } catch (e) {
      data.errors.push(e);
      res.writeHead(400);
      res.end();
    }
  });
  srv.listen(0, '127.0.0.1');
  await once(srv, 'listening');
  t.after(async () => {
    srv.close();
    srv.closeAllConnections();
    if (data.errors.length) throw data.errors[0];
  });
  data.api = 'http://127.0.0.1:' + srv.address().port;
  return data;
}
