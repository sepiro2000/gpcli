import { parseArgs } from 'node:util';
import { createRequire } from 'node:module';
import { CliError, EXIT } from './errors.js';

const descriptions = {
  manifest: 'JSON file relative to cwd (default gpcli.json). Use - for stdin, or for stdout with init.',
  package: 'Android application ID. Defaults to the manifest for inspect and status.',
  artifact: 'Path to an Android .aab or .apk.',
  keystore: 'Local upload keystore. Use GPCLI_STORE_PASSWORD and optionally GPCLI_KEY_PASSWORD.',
  alias: 'Upload key alias in the keystore.',
  brief: 'Localized facts JSON file, or - for stdin. See gpcli schema brief.',
  assets: 'Directory with image subdirectories by language.',
  'prepare-images': 'Opt in to auto-conversion of discovered images.',
  'metadata-only': 'Skip automatic build discovery.',
  'default-language': 'Store default locale, e.g. ko-KR.',
  'contact-email': 'Public support email.',
  'developer-id': 'Numeric Play Console developer ID. Supply as a string to preserve precision.',
  'service-account':
    'A dedicated publisher identity, e.g. gpcli-agent@my-project.iam.gserviceaccount.com.',
  'provision-cloud':
    'Also enable the Play and IAM APIs and create or reuse this service account in its existing Cloud project.',
  'grant-content': 'Include the app content permission needed for Data safety.',
  track: 'Play track ID. Defaults to internal on init and production on status without a manifest.',
  status: 'Choose draft (default), completed, inProgress or halted.',
  'version-code': 'Use an existing Play version on init, or filter status by active artifact version.',
  'user-fraction': 'For inProgress, a number strictly between 0 and 1, e.g. 0.05.',
  type: 'Google Play image type, e.g. icon, featureGraphic or phoneScreenshots.',
  file: 'Input file.',
  serial: 'Explicit adb serial of an authorized Android test device or emulator, e.g. emulator-5554.',
  out: 'New file for the prepared image, signed build or editable store text from inspect.',
  online: 'Check credentials. With a package, also call releases.list.',
  images: 'Include image metadata for all listing languages. Costs 8 extra requests per locale.',
  artifacts: 'Include bundle and APK metadata.',
  testers: 'Include Google Groups for this track.',
  countries: 'Include country availability for this track.',
  csv: 'Reviewed Google Play Data safety CSV file, or - for stdin.',
  'dry-run': 'Offline preview. Never opens an edit or obtains credentials.',
  expect: 'Require an exact local planId or, for sign, the unsigned artifact sha256.',
  'expect-diff': 'Require an exact diffId before staging remote changes.',
  confirm: 'Authorize a write by supplying the exact application ID.',
  'allow-production': 'Explicitly authorize a production track update.',
  'allow-replace':
    'Allow replacement of images, removal of tester groups, or replacing a pending or multi-version release.',
  pretty: 'Indent the JSON result.',
  json: 'Emit JSON (default).',
  help: 'Show help.',
  version: 'Show the CLI version.',
};
type Option = keyof typeof descriptions;
const switches = [
  'metadata-only',
  'prepare-images',
  'provision-cloud',
  'grant-content',
  'online',
  'images',
  'artifacts',
  'dry-run',
  'allow-production',
  'allow-replace',
  'pretty',
  'json',
  'help',
  'version',
] as const;
type Switch = (typeof switches)[number];
export type Options = Partial<Record<Switch, boolean> & Record<Exclude<Option, Switch>, string>>;
const globals: Option[] = ['pretty', 'json', 'help', 'version'];
const commands = {
  help: ['Describe commands and flags with gpcli help [command].', []],
  version: ['Print the installed version.', []],
  guide: ['Return the bundled AI agent workflow and its SKILL.md location.', []],
  schema: ['Return a JSON Schema with gpcli schema [manifest|brief].', []],
  doctor: [
    'List required Console setup and optionally check access. Does not open an edit.',
    ['online', 'package', 'track', 'manifest'],
  ],
  setup: [
    'Administrative setup for one app. Preview with --dry-run. Writes require --expect PLAN_ID and --confirm PACKAGE.',
    [
      'manifest',
      'developer-id',
      'service-account',
      'provision-cloud',
      'grant-content',
      'dry-run',
      'confirm',
      'expect',
      'allow-production',
    ],
  ],
  artifact: [
    'Inspect the embedded Android manifest, signing markers, size and digest without uploading.',
    ['artifact'],
  ],
  sign: [
    'Sign an unsigned release build with an existing upload key, then verify the result locally.',
    ['artifact', 'keystore', 'alias', 'out', 'package', 'expect'],
  ],
  compose: ['Build localized store copy and release notes from facts, offline.', ['brief']],
  image: ['Preview a prepared image and optionally write it to a new file.', ['type', 'file', 'out']],
  capture: [
    'Capture the foreground app on a test device using adb. Save one prepared screenshot locally.',
    ['package', 'serial', 'out', 'type'],
  ],
  init: [
    'Create a publishing manifest without overwriting an existing file.',
    [
      'manifest',
      'package',
      'artifact',
      'brief',
      'assets',
      'prepare-images',
      'metadata-only',
      'track',
      'status',
      'version-code',
      'user-fraction',
      'default-language',
      'contact-email',
    ],
  ],
  plan: [
    'Check all inputs and preview desired state locally. No credentials required.',
    ['manifest', 'expect'],
  ],
  status: [
    'Read review and release lifecycle states without opening an edit.',
    ['package', 'track', 'manifest', 'version-code'],
  ],
  inspect: [
    'Read current store state via a temporary edit, then discard it. --out saves a metadata-only manifest.',
    ['package', 'manifest', 'images', 'artifacts', 'testers', 'countries', 'out'],
  ],
  diff: [
    'Compare the local plan with Google Play in a temporary edit. No uploads or commit.',
    ['manifest', 'expect'],
  ],
  validate: [
    'Stage actual uploads, validate on Google Play and discard the edit.',
    ['manifest', 'expect', 'expect-diff'],
  ],
  publish: [
    'Recompute the diff, stage changes, validate, and commit once. Requires --confirm PACKAGE.',
    ['manifest', 'expect', 'expect-diff', 'dry-run', 'confirm', 'allow-production', 'allow-replace'],
  ],
  share: [
    'Upload directly to Internal App Sharing. Requires --confirm PACKAGE.',
    ['artifact', 'package', 'dry-run', 'expect', 'confirm'],
  ],
  'data-safety': [
    'Submit a reviewed CSV outside edits. Requires --confirm PACKAGE and --expect PLAN_ID.',
    ['package', 'csv', 'dry-run', 'expect', 'confirm'],
  ],
} as const satisfies Record<string, readonly [string, readonly Option[]]>;
export type Command = keyof typeof commands;
export const cliVersion: string = createRequire(import.meta.url)('../package.json').version;

function usage(message: string, command?: string): never {
  throw new CliError(
    'USAGE',
    message,
    EXIT.input,
    'See gpcli help' + (command && Object.hasOwn(commands, command) ? ' ' + command : '') + '.',
  );
}

export function required(value: string | undefined, name: Option): string {
  if (!value?.trim()) usage(`Missing --${name}.`);
  return value;
}

export function help(name?: string) {
  if (name && !Object.hasOwn(commands, name)) usage('Unknown command.');
  const entries = name ? [[name, commands[name as Command]] as const] : Object.entries(commands);
  const options = name
    ? [...commands[name as Command][1], ...globals]
    : (Object.keys(descriptions) as Option[]);
  return {
    version: cliVersion,
    usage: 'gpcli <command> [options]',
    commands: Object.fromEntries(
      entries.map(([cmd, [description, flags]]) => [cmd, { description, flags }]),
    ),
    options: Object.fromEntries(
      options.map((o) => [
        '--' + o,
        {
          type: (switches as readonly string[]).includes(o) ? 'boolean' : 'string',
          description: descriptions[o],
        },
      ]),
    ),
    exitCodes: EXIT,
    auth: 'GPCLI_ACCESS_TOKEN or Google Application Default Credentials (GOOGLE_APPLICATION_CREDENTIALS). Never put credentials in the manifest.',
    safety:
      'Serialize edits per app. inspect, diff and validate create a temporary edit and can invalidate another open edit. Store changes are app-wide. Committed does not mean published.',
  };
}

export function parse(argv: string[]) {
  const aliases: Record<string, string> = { help: 'h', manifest: 'm', version: 'v' };
  const options = Object.fromEntries(
    Object.keys(descriptions).map((key) => [
      key,
      {
        type: (switches as readonly string[]).includes(key) ? ('boolean' as const) : ('string' as const),
        ...(aliases[key] ? { short: aliases[key] } : {}),
      },
    ]),
  );
  const parsed = (() => {
    try {
      return parseArgs({ args: argv, options, allowPositionals: true, strict: true, tokens: true });
    } catch (e) {
      const message = (e as Error).message;
      const flag = /--[a-z-]+/.exec(message)?.[0];
      usage('Unknown flag or missing argument' + (flag ? ' for ' + flag : '') + '.', argv[0]);
    }
  })();
  const opts = parsed.values as Options;
  const [raw = 'help', arg, ...extra] = parsed.positionals;
  if (!Object.hasOwn(commands, raw)) usage('Unknown command.');
  const command = raw as Command;
  const allowed: readonly string[] = [...globals, ...commands[command][1]];
  const used = new Set<string>();
  for (const token of parsed.tokens) {
    if (token.kind !== 'option') continue;
    if (!allowed.includes(token.name)) usage(`Unexpected --${token.name} for ${command}.`, command);
    if (used.has(token.name)) usage('Duplicate --' + token.name + '.', command);
    if (token.value !== undefined && !token.value.trim()) usage('Empty --' + token.name + '.', command);
    used.add(token.name);
  }
  if (extra.length || (arg !== undefined && !['help', 'schema'].includes(command)))
    usage('Unexpected positional argument.', command);
  if (opts.version) return { command: 'version' as const, opts };
  if (opts.help) return { command: 'help' as const, arg: command === 'help' ? arg : command, opts };
  if (command === 'schema' && arg && !['brief', 'manifest'].includes(arg))
    usage('Expected schema manifest or schema brief.');
  if (
    opts['dry-run'] &&
    (opts['expect-diff'] || opts['allow-production'] || opts['allow-replace'] || opts.confirm)
  )
    usage('Dry runs cannot include write flags or --expect-diff.');
  if (opts.package && opts.manifest && ['doctor', 'inspect', 'status'].includes(command))
    usage('Use only one of --package or --manifest.');
  return { command, arg, opts };
}
