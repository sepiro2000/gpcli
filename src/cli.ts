#!/usr/bin/env node
import { readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { extname } from 'node:path';
import { z } from 'zod';
import { inspectArtifact } from './android.js';
import { capture } from './capture.js';
import { cliVersion, help, parse, required } from './commands.js';
import { dataSafety, share } from './direct.js';
import { asError, check } from './errors.js';
import { baseDir, pin, readJson } from './files.js';
import { imageBytes } from './images.js';
import { init } from './init.js';
import { loadPlan } from './plan.js';
import { runEdit } from './publish.js';
import { doctor, inspect, status } from './read.js';
import {
  imageTypes,
  manifestSchema,
  packageSchema,
  schema,
  trackSchema,
  versionSchema,
} from './schema.js';
import { setup } from './setup.js';
import { sign } from './sign.js';
import { compose } from './text.js';
import { PlayClient } from './transport.js';

async function run(client: PlayClient, { command, opts, arg }: ReturnType<typeof parse>) {
  const file = opts.manifest ?? 'gpcli.json';
  const packageName = opts.package ? packageSchema.parse(opts.package) : undefined;
  const track = opts.track ? trackSchema.parse(opts.track) : undefined;
  const direct = { confirm: opts.confirm, expect: opts.expect, dryRun: opts['dry-run'] };
  switch (command) {
    case 'version':
      return { version: cliVersion };
    case 'guide': {
      const path = fileURLToPath(new URL('../skills/gpcli/SKILL.md', import.meta.url));
      return { path, markdown: await readFile(path, 'utf8') };
    }
    case 'help':
      return help(arg);
    case 'schema':
      return schema(arg ?? 'manifest');
    case 'setup':
      return setup(
        client,
        manifestSchema.parse(await readJson(file)),
        {
          ...direct,
          developerId: required(opts['developer-id'], 'developer-id'),
          email: required(opts['service-account'], 'service-account'),
          cloud: opts['provision-cloud'],
          dataSafety: opts['grant-content'],
          allowProduction: opts['allow-production'],
        },
        opts['provision-cloud'] ? PlayClient.cloud(controller.signal) : undefined,
      );
    case 'compose':
      return compose(await readJson(required(opts.brief, 'brief')));
    case 'artifact':
      return inspectArtifact(process.cwd(), required(opts.artifact, 'artifact'), { inspectOnly: true });
    case 'sign':
      return sign(
        {
          artifact: required(opts.artifact, 'artifact'),
          out: required(opts.out, 'out'),
          keystore: required(opts.keystore, 'keystore'),
          alias: required(opts.alias, 'alias'),
          packageName,
          expected: opts.expect,
        },
        controller.signal,
      );
    case 'image': {
      const type = z.enum(imageTypes).parse(required(opts.type, 'type'));
      const { info, bytes } = await imageBytes(process.cwd(), type, {
        file: required(opts.file, 'file'),
        prepare: true,
      });
      if (opts.out) {
        check(
          (info.mime === 'image/png' ? ['.png'] : ['.jpg', '.jpeg']).includes(
            extname(opts.out).toLowerCase(),
          ),
          `Choose the output extension for ${info.mime}.`,
          opts.out,
        );
        await writeFile(opts.out, bytes, { flag: 'wx', mode: 0o600 });
      }
      return { ...info, output: opts.out };
    }
    case 'capture':
      return capture(
        {
          packageName: required(packageName, 'package'),
          serial: required(opts.serial, 'serial'),
          out: required(opts.out, 'out'),
          type: z.enum(imageTypes).parse(opts.type ?? 'phoneScreenshots'),
        },
        controller.signal,
      );
    case 'init':
      return init({
        manifest: file,
        artifact: opts.artifact,
        packageName,
        track,
        status: opts.status,
        versionCode: opts['version-code'],
        userFraction: opts['user-fraction'] ? Number(opts['user-fraction']) : undefined,
        defaultLanguage: opts['default-language'],
        contactEmail: opts['contact-email'],
        brief: opts.brief,
        assets: opts.assets,
        prepareImages: opts['prepare-images'],
        metadataOnly: opts['metadata-only'],
      });
    case 'share':
      return share(client, packageName, required(opts.artifact, 'artifact'), direct);
    case 'data-safety':
      return dataSafety(client, required(packageName, 'package'), required(opts.csv, 'csv'), direct);
    case 'doctor':
    case 'inspect':
    case 'status': {
      const source =
        packageName || (command === 'doctor' && !opts.manifest)
          ? undefined
          : manifestSchema.parse(await readJson(file));
      const target = packageName ?? source?.packageName;
      const selected = track ?? source?.release?.track ?? 'production';
      if (command === 'doctor') return doctor(client, Boolean(opts.online), target, selected);
      if (command === 'status')
        return status(
          client,
          required(target, 'package'),
          selected,
          opts['version-code'] ? String(versionSchema.parse(opts['version-code'])) : undefined,
        );
      return inspect(client, required(target, 'package'), {
        out: opts.out,
        images: opts.images,
        artifacts: opts.artifacts,
        testers: opts.testers ? trackSchema.parse(opts.testers) : undefined,
        countries: opts.countries ? trackSchema.parse(opts.countries) : undefined,
      });
    }
    case 'plan':
    case 'diff':
    case 'validate':
    case 'publish': {
      const plan = await loadPlan(file);
      if (command === 'plan' || opts['dry-run']) {
        pin(plan.planId, opts.expect);
        return { ...plan, state: 'planned', committed: false };
      }
      return runEdit(client, command, plan, baseDir(file), {
        confirm: opts.confirm,
        expect: opts.expect,
        expectDiff: opts['expect-diff'],
        allowProduction: opts['allow-production'],
        allowReplace: opts['allow-replace'],
      });
    }
  }
}

const controller = new AbortController();
const stop = () => controller.abort();
process.once('SIGINT', stop);
process.once('SIGTERM', stop);
const argv = process.argv.slice(2);
let command: string | undefined;
let result;
try {
  const parsed = parse(argv);
  command = parsed.command;
  const data = await run(new PlayClient(undefined, controller.signal), parsed);
  result = { ok: true, schemaVersion: 1, command, data };
} catch (cause) {
  const error = asError(cause);
  result = { ok: false, schemaVersion: 1, command, error: error.toJSON() };
  process.exitCode = error.exitCode;
}
process.stdout.write(JSON.stringify(result, null, argv.includes('--pretty') ? 2 : 0) + '\n');
