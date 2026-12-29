import { z } from 'zod';

const text = z
  .string()
  .regex(/\S/, 'Must contain non-whitespace text.')
  .refine((s) => !s.includes('\0') && s.isWellFormed(), 'Invalid Unicode or NUL character.');
const shortLine = text.refine((s) => !/[\r\n]/.test(s), 'Expected a single line.');
const path = shortLine.max(4096);
export const packageSchema = z
  .string()
  .max(255)
  .regex(
    /^[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z][A-Za-z0-9_]*)+$/,
    'Expected an Android application ID, e.g. com.example.app.',
  );
export const languageSchema = z
  .string()
  .regex(/^[a-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$/, 'Expected a BCP-47 tag, e.g. ko-KR.')
  .refine((tag) => {
    try {
      new Intl.Locale(tag);
      return true;
    } catch {
      return false;
    }
  }, 'Invalid language tag.');
const trackPattern = /^[\p{L}\p{N}][\p{L}\p{N}_.:-]*(?: [\p{L}\p{N}_.:-]+)*$/u;
export const trackSchema = z
  .string()
  .min(1)
  .max(128)
  .regex(trackPattern, 'Use a Play track name, e.g. internal, beta or production.');
export const production = (track: string) => /(^|:)production$/i.test(track);
export const versionSchema = z.union([
  z.int().min(1).max(2100000000),
  z
    .string()
    .regex(/^[1-9]\d{0,9}$/)
    .refine((s) => Number(s) <= 2100000000, 'Version codes must be at most 2100000000.'),
]);
export const statuses = ['draft', 'inProgress', 'completed', 'halted'] as const;
export const imageTypes = [
  'icon',
  'featureGraphic',
  'tvBanner',
  'phoneScreenshots',
  'sevenInchScreenshots',
  'tenInchScreenshots',
  'wearScreenshots',
  'tvScreenshots',
] as const;
export type ImageType = (typeof imageTypes)[number];
export const isScreenshot = (type: ImageType) => type.endsWith('Screenshots');
export const limits = { title: 30, shortDescription: 80, fullDescription: 4000, releaseNotes: 500 };
const unique = (items: unknown[]) => new Set(items).size === items.length;
const filled = (o: object) => Object.keys(o).length > 0;
const notEmpty = 'Specify at least one field.';
const content = (maxLength: number) =>
  z
    .union([text.meta({ maxLength }), z.strictObject({ file: path })])
    .describe('Literal text or a UTF-8 file relative to the manifest.');
const image = z.union([
  path,
  z.strictObject({
    file: path,
    prepare: z
      .boolean()
      .optional()
      .describe(
        'Opt in to local format conversion and resizing. Fixed-size graphics are center-cropped.',
      ),
    aiGenerated: z.boolean().optional().describe('Optional developer attestation. Omit when unknown.'),
  }),
]);
const screenSet = z.array(image).min(1).max(8).meta({ uniqueItems: true });
const images = z
  .strictObject({
    icon: image.optional(),
    featureGraphic: image.optional(),
    tvBanner: image.optional(),
    phoneScreenshots: screenSet.optional(),
    sevenInchScreenshots: screenSet.optional(),
    tenInchScreenshots: screenSet.optional(),
    wearScreenshots: screenSet.optional(),
    tvScreenshots: screenSet.optional(),
  })
  .refine(filled, notEmpty)
  .describe('Replace only the specified image types, in array order. Omitted types are preserved.');
const website = z.url({ protocol: /^https?$/ }).refine((url) => {
  const u = new URL(url);
  return !u.username && !u.password;
}, 'URLs containing credentials are not allowed.');
const video = website.refine(
  (url) => /^(?:(?:www|m)\.)?(?:youtube\.com|youtu\.be)$/i.test(new URL(url).hostname),
  'Use a YouTube video URL.',
);
const listing = z
  .strictObject({
    title: content(limits.title).optional().describe('App name, up to 30 characters.'),
    shortDescription: content(limits.shortDescription)
      .optional()
      .describe('Single line, up to 80 characters.'),
    fullDescription: content(limits.fullDescription).optional().describe('Up to 4,000 characters.'),
    video: video.optional(),
    images: images.optional(),
  })
  .refine(filled, notEmpty);
const details = z
  .strictObject({
    contactEmail: z.email().optional(),
    contactPhone: shortLine.max(64).optional(),
    contactWebsite: website.optional(),
    defaultLanguage: languageSchema.optional(),
  })
  .refine(filled, notEmpty);
const testing = z
  .strictObject({
    createClosedTrack: z.literal(true).optional(),
    googleGroups: z
      .array(z.email())
      .min(1)
      .refine((a) => unique(a.map((s) => s.toLowerCase())), 'Duplicate group.')
      .optional()
      .describe(
        'Desired Google Groups for this track. Omit to preserve. Email tester lists are not supported by Google.',
      ),
  })
  .refine(filled, notEmpty);

const release = z
  .strictObject({
    track: trackSchema,
    status: z.enum(statuses),
    artifact: path
      .optional()
      .describe('Path to a signed .aab or .apk. Use either artifact or versionCodes.'),
    versionCodes: z
      .array(versionSchema)
      .min(1)
      .refine((a) => unique(a.map(String)), 'Duplicate version code.')
      .optional()
      .describe('Existing version codes to promote or update, without uploading a binary.'),
    retainVersionCodes: z
      .array(versionSchema)
      .min(1)
      .refine((a) => unique(a.map(String)), 'Duplicate version code.')
      .optional()
      .describe('Other existing version codes to keep with an uploaded artifact.'),
    name: shortLine.optional(),
    releaseNotes: z
      .record(languageSchema, content(limits.releaseNotes))
      .refine(filled, notEmpty)
      .optional()
      .describe('Up to 500 characters per language.'),
    userFraction: z.number().gt(0).lt(1).optional().describe('Fraction e.g. 0.1 for a 10% rollout.'),
    inAppUpdatePriority: z.int().min(0).max(5).optional(),
    countryTargeting: z
      .strictObject({
        countries: z
          .array(z.string().regex(/^[A-Z]{2}$/))
          .min(1)
          .refine(unique, 'Repeated country.'),
        includeRestOfWorld: z.boolean().optional(),
      })
      .optional(),
    mapping: path.optional().describe('ProGuard/R8 mapping.txt for this upload.'),
    nativeSymbols: path.optional().describe('Native debug symbols .zip for this upload.'),
  })
  .superRefine((v, ctx) => {
    const issue = (key: string, message: string) =>
      ctx.addIssue({ code: 'custom', path: [key], message });
    if (Boolean(v.artifact) === Boolean(v.versionCodes))
      issue('artifact', 'Specify exactly one of artifact or versionCodes.');
    if (!v.artifact && (v.mapping || v.nativeSymbols || v.retainVersionCodes))
      issue('artifact', 'Mapping, symbols and retainVersionCodes require artifact.');
    if (v.status === 'inProgress' && v.userFraction === undefined)
      issue('userFraction', 'A staged rollout needs userFraction, e.g. 0.1.');
    if (v.userFraction !== undefined && !['inProgress', 'halted'].includes(v.status))
      issue('userFraction', 'Only use userFraction for inProgress or halted.');
    if (v.status === 'halted' && v.artifact)
      issue('status', 'Use versionCodes to halt a staged release.');
    if (v.countryTargeting && !(v.status === 'inProgress' && production(v.track)))
      issue(
        'countryTargeting',
        'Country targeting is only available for inProgress production releases.',
      );
  });

export const manifestSchema = z
  .strictObject({
    $schema: z.string().optional(),
    schemaVersion: z.literal(1),
    packageName: packageSchema,
    details: details.optional(),
    listings: z.record(languageSchema, listing).refine(filled, notEmpty).optional(),
    testing: z.record(trackSchema, testing).refine(filled, notEmpty).optional(),
    release: release.optional(),
    review: z
      .enum(['submit', 'defer'])
      .optional()
      .describe(
        'Default submit. defer requests changesNotSentForReview, subject to Google restrictions.',
      ),
  })
  .superRefine((v, ctx) => {
    if (!(v.details || v.listings || v.release || v.testing))
      ctx.addIssue({
        code: 'custom',
        message: 'Nothing to publish. Supply details, listings, testing or release.',
      });
    for (const [track, config] of Object.entries(v.testing ?? {})) {
      if (
        production(track) ||
        (config.createClosedTrack && /(^|:)(qa|internal|alpha|beta)$/i.test(track))
      )
        ctx.addIssue({
          code: 'custom',
          path: ['testing', track],
          message: 'Use a custom track name for creation. Production cannot have testers.',
        });
      if (config.createClosedTrack && track.includes(':') && !/^(wear|automotive):[^:]+$/.test(track))
        ctx.addIssue({
          code: 'custom',
          path: ['testing', track],
          message: 'Only wear: and automotive: are supported for new form-factor tracks.',
        });
    }
  });
export type Manifest = z.infer<typeof manifestSchema>;
export type SourceText = z.infer<ReturnType<typeof content>>;
export type ImageSource = z.infer<typeof image>;
export type Details = z.infer<typeof details>;

export const briefSchema = z
  .record(
    languageSchema,
    z.strictObject({
      title: shortLine.meta({ maxLength: limits.title }),
      summary: shortLine.meta({
        maxLength: limits.shortDescription,
        description: 'A single sentence describing the main benefit.',
      }),
      intro: text.optional(),
      features: z
        .array(z.union([shortLine, z.strictObject({ name: shortLine, benefit: shortLine })]))
        .min(1),
      closing: text.optional(),
      changes: z.array(shortLine).min(1).optional(),
      video: video.optional(),
    }),
  )
  .refine(filled, 'Provide at least one language.');
export type Brief = z.infer<typeof briefSchema>;

export function schema(name: string) {
  if (name !== 'brief' && name !== 'manifest') throw new Error('Unknown schema');
  // Zod refinements are executable code. Mirror structural dependencies in
  // the schema so agents can generate valid inputs without a trial upload.
  return z.toJSONSchema(name === 'brief' ? briefSchema : manifestSchema, {
    io: 'input',
    override({ jsonSchema: s }) {
      // Python's re and many non-JS validators cannot compile Unicode property
      // escapes. Leave exact non-ASCII category checks to the CLI.
      if (s.pattern === trackPattern.source) {
        s.pattern =
          /^(?:[A-Za-z0-9]|[^\u0000-\u007f])(?: ?(?:[A-Za-z0-9_.:-]|[^\u0000-\u007f]))*$/.source;
        s.description =
          'Play track ID. Start with a letter or number. Use letters, numbers, _, ., :, - and single spaces.';
      }
      if (s.type === 'object') s.minProperties = 1;
      if (s.type === 'object' && s.properties?.packageName) {
        s.anyOf = ['details', 'listings', 'testing', 'release'].map((key) => ({ required: [key] }));
      }
      if (s.type === 'object' && s.properties?.artifact && s.properties?.versionCodes) {
        s.oneOf = [{ required: ['artifact'] }, { required: ['versionCodes'] }];
        s.dependentRequired = {
          mapping: ['artifact'],
          nativeSymbols: ['artifact'],
          retainVersionCodes: ['artifact'],
        };
        s.allOf = [
          {
            if: { properties: { status: { const: 'inProgress' } } },
            then: { required: ['userFraction'] },
          },
          { if: { properties: { status: { const: 'halted' } } }, then: { required: ['versionCodes'] } },
          {
            if: { required: ['userFraction'] },
            then: { properties: { status: { enum: ['inProgress', 'halted'] } } },
          },
          {
            if: { required: ['countryTargeting'] },
            then: {
              properties: {
                status: { const: 'inProgress' },
                track: { pattern: '(^|:)[pP][rR][oO][dD][uU][cC][tT][iI][oO][nN]$' },
              },
            },
          },
        ];
      }
    },
  });
}
