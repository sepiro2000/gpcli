import { resolve } from 'node:path';
import sharp from 'sharp';
import { check, CliError, EXIT } from './errors.js';
import { MiB, readBytes, sha256, type FileInfo } from './files.js';
import { isScreenshot, type ImageSource, type ImageType } from './schema.js';

export const fixedSize: Partial<Record<ImageType, [number, number]>> = {
  icon: [512, 512],
  featureGraphic: [1024, 500],
  tvBanner: [1280, 720],
};
export const aiStates = {
  yes: 'aiGeneratedStateAiGeneratedDeveloperAttested',
  no: 'aiGeneratedStateNotAiGenerated',
};

export type PlannedImage = FileInfo & {
  width: number;
  height: number;
  prepare?: boolean;
  aiGenerated?: boolean;
};

const imageOptions = { limitInputPixels: 40_000_000, failOn: 'warning' } as const;
const maxSize = (type: ImageType) => (type === 'icon' ? MiB : isScreenshot(type) ? 8 * MiB : 15 * MiB);

function checkPixels(type: ImageType, width: number, height: number, file: string) {
  const fixed = fixedSize[type];
  if (fixed) {
    check(
      width === fixed[0] && height === fixed[1],
      `${type} must be ${fixed[0]} × ${fixed[1]} px.`,
      file,
      'Use { "file": "...", "prepare": true } to resize and center-crop, then review the result.',
    );
    return;
  }
  const min = Math.min(width, height);
  const max = Math.max(width, height);
  check(min >= 320 && max <= 3840, 'Screenshots must be 320–3840 px on each side.', file);
  if (type === 'wearScreenshots')
    check(min === max && min >= 384, 'Wear OS screenshots must be square and at least 384 px.', file);
  if (type !== 'tvScreenshots') check(max <= min * 2.3, 'Screenshot aspect ratio exceeds 2.3:1.', file);
}

async function prepare(input: Buffer, type: ImageType) {
  let pipeline = sharp(input, imageOptions).rotate().toColourspace('srgb');
  const fixed = fixedSize[type];
  if (fixed) pipeline = pipeline.resize(fixed[0], fixed[1], { fit: 'cover', position: 'centre' });
  else pipeline = pipeline.resize(3840, 3840, { fit: 'inside', withoutEnlargement: true });
  if (type === 'icon') pipeline = pipeline.ensureAlpha();
  else pipeline = pipeline.flatten({ background: '#ffffff' }).removeAlpha();
  const png = await pipeline.clone().png({ compressionLevel: 9 }).toBuffer();
  if (png.length <= maxSize(type) || type === 'icon') return png;
  return pipeline.jpeg({ quality: 92, chromaSubsampling: '4:4:4' }).toBuffer();
}

export async function imageBytes(root: string, type: ImageType, source: ImageSource) {
  const { file, prepare } = typeof source === 'string' ? { file: source } : source;
  const input = await readBytes(resolve(root, file), prepare ? 64 * MiB : maxSize(type));
  return imageFromBytes(input, type, source);
}

export async function imageFromBytes(input: Buffer, type: ImageType, source: ImageSource) {
  const { file, prepare: convert, aiGenerated } = typeof source === 'string' ? { file: source } : source;
  try {
    const original = await sharp(input, imageOptions).metadata();
    check(
      ['png', 'jpeg', ...(convert ? ['webp'] : [])].includes(original.format) &&
        (original.pages ?? 1) === 1,
      'Supply a single PNG or JPEG. WebP requires prepare.',
      file,
    );
    const bytes = convert ? await prepare(input, type) : input;
    const decoded = sharp(bytes, imageOptions);
    const m = await decoded.metadata();
    const { width, height, format } = m;
    check(
      !m.orientation || m.orientation === 1,
      'Rotate the encoded image or enable prepare to apply EXIF orientation.',
      file,
    );
    checkPixels(type, width, height, file);
    if (type === 'icon') {
      check(
        format === 'png' && m.channels === 4 && m.hasAlpha && m.depth === 'uchar' && !m.isPalette,
        'Icon must be a 32-bit RGBA PNG.',
        file,
        'Set prepare to true to convert automatically.',
      );
    } else if (format === 'png') {
      check(
        !m.hasAlpha && m.channels === 3 && m.depth === 'uchar' && !m.isPalette,
        'Use a JPEG or a 24-bit RGB PNG without alpha.',
        file,
        'Set prepare to true to flatten onto white.',
      );
    }
    check(bytes.length <= maxSize(type), 'Prepared image exceeds the file size limit.', file);
    // Decode all pixels. Header-only checks let truncated images reach an edit.
    if (!convert) await decoded.resize(1, 1).raw().toBuffer();
    const info: PlannedImage = {
      file,
      size: bytes.length,
      sha256: sha256(bytes),
      mime: `image/${format}`,
      width,
      height,
      ...(convert ? { prepare: true } : {}),
      ...(aiGenerated === undefined ? {} : { aiGenerated }),
    };
    return { info, bytes };
  } catch (e) {
    if (e instanceof CliError) throw e;
    throw new CliError(
      'INVALID_IMAGE',
      'Could not decode the image.',
      EXIT.input,
      'Check the image data and dimensions (maximum 40 megapixels).',
      { file, type },
    );
  }
}
