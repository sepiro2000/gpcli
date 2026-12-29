import { open } from 'node:fs/promises';
import { extname, resolve } from 'node:path';
import { crc32 } from 'node:zlib';
import { BinaryReader, WireType } from '@bufbuild/protobuf/wire';
import { openPromise, type Entry, type ZipFile } from 'yauzl';
import { check, CliError, EXIT } from './errors.js';
import { fingerprint, MiB, sizeOf } from './files.js';
import { packageSchema, versionSchema } from './schema.js';

type Element = { name: string; attributes: Map<string, string> };
const androidNamespace = 'http://schemas.android.com/apk/res/android';

// Only decode the XML element fields we need from AAPT2 Resources.proto. Keep
// the parser depth bounded even if the input has a deeply nested layout.
function* bytes(message: Uint8Array, field: number) {
  const reader = new BinaryReader(message);
  while (reader.pos < reader.len) {
    const [id, type] = reader.tag();
    if (id === field && type === WireType.LengthDelimited) yield reader.bytes();
    else reader.skip(type, id);
  }
}

function first(message: Uint8Array, field: number) {
  return bytes(message, field).next().value ?? new Uint8Array(0);
}
function stringField(message: Uint8Array, field: number) {
  return new TextDecoder('utf-8', { fatal: true }).decode(first(message, field));
}
function attributeValue(attribute: Uint8Array): string {
  // AAPT2 may strip the raw string, leaving only a compiled Item.prim.
  const item = first(attribute, 6);
  const primitive = new BinaryReader(first(item, 7));
  while (primitive.pos < primitive.len) {
    const [field, type] = primitive.tag();
    if (type === WireType.Varint && [6, 7, 8].includes(field)) return String(primitive.uint32());
    primitive.skip(type, field);
  }
  return stringField(attribute, 3) || stringField(first(item, 2), 1);
}
function element(message: Uint8Array): Element {
  const attributes = new Map<string, string>();
  for (const attr of bytes(message, 4)) {
    const ns = stringField(attr, 1);
    if (!ns || ns === androidNamespace) attributes.set(stringField(attr, 2), attributeValue(attr));
  }
  return { name: stringField(message, 3), attributes };
}
function* bundleElements(data: Buffer) {
  const manifest = first(data, 1);
  yield element(manifest);
  for (const child of bytes(manifest, 5)) {
    const el = first(child, 1);
    if (el.length) yield element(el);
  }
}

// APKs use Android's binary XML chunks (ResourceTypes.h). Resolve string pool
// indices on demand, including UTF-8 and UTF-16 extended length prefixes.
function stringPool(chunk: Buffer, header: number) {
  const count = chunk.readUInt32LE(8);
  const utf8 = Boolean(chunk.readUInt32LE(16) & 0x100);
  const base = chunk.readUInt32LE(20);
  check(header >= 28 && header + 4 * count <= base && base <= chunk.length, 'Invalid XML string pool.');
  return function lookup(index: number): string {
    if (index === 0xffffffff) return '';
    check(index < count, 'Invalid XML string index.');
    let p = base + chunk.readUInt32LE(header + 4 * index);
    function len8() {
      const v = chunk.readUInt8(p++);
      return v & 128 ? ((v & 127) << 8) + chunk.readUInt8(p++) : v;
    }
    let size: number;
    if (utf8) {
      len8(); // code units
      size = len8();
    } else {
      size = chunk.readUInt16LE(p);
      p += 2;
      if (size & 0x8000) {
        size = (size & 0x7fff) * 65536 + chunk.readUInt16LE(p);
        p += 2;
      }
      size *= 2;
    }
    check(p + size <= chunk.length, 'Invalid XML string length.');
    return chunk.toString(utf8 ? 'utf8' : 'utf16le', p, p + size);
  };
}
function* apkElements(data: Buffer) {
  check(data.readUInt16LE(0) === 3 && data.readUInt32LE(4) === data.length, 'Invalid APK binary XML.');
  let lookup: ReturnType<typeof stringPool> | undefined;
  let depth = 0;
  for (let offset = data.readUInt16LE(2); offset < data.length;) {
    const type = data.readUInt16LE(offset);
    const header = data.readUInt16LE(offset + 2);
    const size = data.readUInt32LE(offset + 4);
    check(header >= 8 && size >= header && offset + size <= data.length, 'Invalid XML chunk.');
    const chunk = data.subarray(offset, offset + size);
    offset += size;
    if (type === 1) lookup = stringPool(chunk, header);
    if (type === 0x103) depth--;
    if (type !== 0x102 || ++depth > 2) continue;
    check(lookup, 'Missing XML string pool.');
    const name = lookup(chunk.readUInt32LE(header + 4));
    const start = header + chunk.readUInt16LE(header + 8);
    const stride = chunk.readUInt16LE(header + 10);
    const count = chunk.readUInt16LE(header + 12);
    check(stride >= 20 && start + count * stride <= size, 'Invalid XML attribute list.');
    const attributes = new Map<string, string>();
    for (let p = start; p < start + count * stride; p += stride) {
      const ns = lookup(chunk.readUInt32LE(p));
      if (ns && ns !== androidNamespace) continue;
      const key = lookup(chunk.readUInt32LE(p + 4));
      const valueType = chunk.readUInt8(p + 15);
      const value = chunk.readUInt32LE(p + 16);
      const raw = lookup(chunk.readUInt32LE(p + 8));
      attributes.set(key, valueType === 3 ? lookup(value) : valueType >= 16 ? String(value) : raw);
    }
    yield { name, attributes };
  }
}

function metadata(elements: Iterable<Element>) {
  let packageName: string | undefined,
    versionCode: string | undefined,
    versionName: string | undefined,
    targetSdk: string | undefined;
  let debuggable = false;
  const permissions = new Set<string>();
  for (const { name, attributes: a } of elements) {
    if (name === 'manifest') {
      packageName = a.get('package');
      versionCode = a.get('versionCode');
      versionName = a.get('versionName');
    }
    if (name === 'uses-sdk') targetSdk = a.get('targetSdkVersion');
    if (name === 'application')
      debuggable = ['true', '1', '4294967295'].includes(a.get('debuggable') ?? '');
    if (name.startsWith('uses-permission') && a.has('name')) permissions.add(a.get('name')!);
  }
  check(
    packageName && packageSchema.safeParse(packageName).success,
    'AndroidManifest.xml has no valid application ID.',
  );
  check(
    versionCode && versionSchema.safeParse(versionCode).success,
    'Invalid or missing Android versionCode.',
  );
  return {
    packageName,
    versionCode,
    versionName,
    targetSdk,
    debuggable,
    permissions: [...permissions].sort(),
  };
}

async function manifestBytes(zip: ZipFile, entry: Entry) {
  check(entry.uncompressedSize <= 16 * MiB && !entry.isEncrypted(), 'Invalid Android manifest in ZIP.');
  const input = await zip.openReadStreamPromise(entry);
  const parts: Buffer[] = [];
  for await (const part of input) parts.push(part);
  const content = Buffer.concat(parts);
  check(crc32(content) === entry.crc32, 'Android manifest failed its CRC check.');
  return content;
}

async function signingBlock(path: string, directoryOffset: number) {
  if (directoryOffset < 16) return false;
  const handle = await open(path, 'r');
  try {
    const marker = Buffer.alloc(16);
    await handle.read(marker, 0, 16, directoryOffset - 16);
    return marker.toString('ascii') === 'APK Sig Block 42';
  } finally {
    await handle.close();
  }
}

async function inspectArchive(path: string, kind: 'apk' | 'aab') {
  const zip = await openPromise(path, { autoClose: false, strictFileNames: true });
  try {
    const key = kind === 'apk' ? 'AndroidManifest.xml' : 'base/manifest/AndroidManifest.xml';
    let manifest: Entry | undefined;
    // The cursor starts at the central directory before the first read.
    const block = kind === 'apk' && (await signingBlock(path, Number(zip.readEntryCursor)));
    const signatures = new Set<string>();
    const certificates = new Set<string>();
    let bundleConfig = false;
    for await (const e of zip.eachEntry()) {
      if (e.fileName === key) {
        check(!manifest, 'Duplicate manifest in archive.');
        manifest = e;
      }
      if (e.fileName === 'BundleConfig.pb') bundleConfig = true;
      const signer = /^META-INF\/([^/]+)\.(SF|RSA|EC|DSA)$/i.exec(e.fileName);
      if (signer) (signer[2]!.toUpperCase() === 'SF' ? signatures : certificates).add(signer[1]!);
    }
    check(
      manifest && (kind === 'apk' || bundleConfig),
      `Missing ${key} or BundleConfig.pb in the Android archive.`,
      path,
    );
    const data = await manifestBytes(zip, manifest);
    const signingMarker = block
      ? 'apkSigningBlock'
      : [...certificates].some((key) => signatures.has(key))
        ? 'jar'
        : null;
    return { ...metadata(kind === 'apk' ? apkElements(data) : bundleElements(data)), signingMarker };
  } finally {
    zip.close();
  }
}

export async function inspectArtifact(
  root: string,
  file: string,
  opts: { packageName?: string; forSharing?: boolean; inspectOnly?: boolean } = {},
) {
  const path = resolve(root, file);
  const kind = extname(file).toLowerCase().slice(1);
  check(kind === 'aab' || kind === 'apk', 'Expected an .aab or .apk file.', file);
  const max = (opts.forSharing ? (kind === 'apk' ? 1 : 10) : kind === 'apk' ? 10 : 50) * 1024 * MiB;
  await sizeOf(path, max);
  let info;
  try {
    info = await inspectArchive(path, kind);
  } catch (e) {
    if (e instanceof CliError) throw e;
    throw new CliError(
      'INVALID_ARTIFACT',
      'Cannot read the compiled manifest or ZIP directory.',
      EXIT.input,
      'Use an Android release build, with its original .aab or .apk extension.',
      { file },
    );
  }
  if (opts.packageName && info.packageName !== opts.packageName)
    throw new CliError(
      'PACKAGE_MISMATCH',
      'Build application ID differs from the target.',
      EXIT.input,
      'Check the build variant and manifest.',
      { file, actual: info.packageName, expected: opts.packageName },
    );
  if (!opts.inspectOnly && !opts.forSharing) {
    check(
      info.signingMarker,
      'Missing signing metadata. Supply a signed release build.',
      file,
      'Sign through your build system or use gpcli sign with your existing upload key.',
    );
    check(!info.debuggable, 'Debuggable builds cannot be published to a track.', file);
  }
  const mime = kind === 'apk' ? 'application/vnd.android.package-archive' : 'application/octet-stream';
  return { ...(await fingerprint(root, file, max, mime)), kind: kind as 'apk' | 'aab', ...info };
}

export type Artifact = Awaited<ReturnType<typeof inspectArtifact>>;
