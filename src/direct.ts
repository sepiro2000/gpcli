import { parse } from 'csv-parse/sync';
import { inspectArtifact } from './android.js';
import { check, CliError, EXIT } from './errors.js';
import { digest, MiB, pin, readText, sha256 } from './files.js';
import { confirmPackage } from './publish.js';
import { api, type PlayClient, segment, uncertain } from './transport.js';
import { uploadFile } from './upload.js';

export function csvSummary(input: string) {
  let records: string[][];
  try {
    records = parse(input, { bom: true, skip_empty_lines: true, max_record_size: 65536 });
  } catch {
    throw new CliError(
      'INVALID_CSV',
      'Could not parse the Data safety CSV.',
      EXIT.input,
      'Export a fresh template from Play Console.',
    );
  }
  const [header, ...rows] = records;
  check(
    header &&
      header.length >= 4 &&
      /^question id/i.test(header[0]!) &&
      /^response( id)?\b/i.test(header[1]!) &&
      /^response value$/i.test(header[2]!) &&
      /^answer requirement$/i.test(header[3]!),
    'Expected a Google Play Data safety CSV header.',
  );
  const ids = new Set<string>(),
    selected = new Set<string>();
  let answered = 0;
  for (const [i, row] of rows.entries()) {
    const [id, answer, value, requirement] = row as [string, string, string, string];
    const field = 'row ' + (i + 2);
    check(
      id.trim() && !ids.has(JSON.stringify([id, answer])),
      'Missing or duplicate question/response ID.',
      field,
    );
    ids.add(JSON.stringify([id, answer]));
    check(['TRUE', 'FALSE', ''].includes(value), 'Response value must be TRUE, FALSE or empty.', field);
    check(value || requirement !== 'REQUIRED', 'Missing required response.', field);
    if (requirement === 'SINGLE_CHOICE' && value === 'TRUE') {
      check(!selected.has(id), 'Duplicate answer for a single-choice question.', field);
      selected.add(id);
    }
    if (value) answered++;
  }
  check(answered > 0, 'The Data safety CSV has no answers.');
  return { rows: rows.length, answered, sha256: sha256(input) };
}

type DirectOptions = { confirm?: string; expect?: string; dryRun?: boolean };
export async function dataSafety(
  client: PlayClient,
  packageName: string,
  csv: string,
  opts: DirectOptions,
) {
  const text = await readText(csv, 5 * MiB);
  const summary = csvSummary(text);
  const planId = digest({ packageName, operation: 'dataSafety', ...summary });
  const info = { packageName, planId, ...summary };
  pin(planId, opts.expect);
  if (opts.dryRun)
    return {
      ...info,
      state: 'previewed',
      warnings: [
        'This directly overwrites the Data safety declaration outside an edit. Only the CSV structure was checked. Verify each answer against the app and its SDKs.',
      ],
    };
  confirmPackage(packageName, opts.confirm);
  check(opts.expect, 'Provide --expect with the reviewed data-safety --dry-run planId.');
  await client
    .json('POST', `${api}/${segment(packageName)}/dataSafety`, { safetyLabels: text })
    .catch((e) => uncertain(e, 'Data safety submission'));
  return { ...info, state: 'submitted' };
}

type Shared = { downloadUrl: string; certificateFingerprint?: string; sha256?: string };
export async function share(
  client: PlayClient,
  packageName: string | undefined,
  file: string,
  opts: DirectOptions,
) {
  const artifact = await inspectArtifact(process.cwd(), file, { packageName, forSharing: true });
  const target = artifact.packageName;
  const planId = digest({ operation: 'share', artifact });
  pin(planId, opts.expect);
  if (opts.dryRun) return { packageName: target, artifact, planId, state: 'previewed' };
  confirmPackage(target, opts.confirm);
  const type = artifact.kind === 'aab' ? 'bundle' : 'apk';
  const path = `${api}/internalappsharing/${segment(target)}/artifacts/${type}`;
  const response = await uploadFile<Shared>(client, path, process.cwd(), artifact).catch((e) =>
    uncertain(e, 'internal app sharing upload'),
  );
  if (!response?.downloadUrl || (response.sha256 && response.sha256.toLowerCase() !== artifact.sha256)) {
    throw new CliError(
      'OUTCOME_UNKNOWN',
      'Internal sharing returned incomplete or inconsistent metadata.',
      EXIT.uncertain,
      'Check Play Console before retrying. Do not distribute an unverified link.',
    );
  }
  return {
    packageName: target,
    artifact,
    planId,
    state: 'shared',
    downloadUrl: response.downloadUrl,
    certificateFingerprint: response.certificateFingerprint,
  };
}
