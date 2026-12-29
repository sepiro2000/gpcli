import { withEdit } from './edit.js';
import { asError, conflict } from './errors.js';
import { digest, pin } from './files.js';
import type { Plan } from './plan.js';
import { releaseActions } from './release.js';
import { production } from './schema.js';
import { storeActions, testingActions } from './store.js';
import { resolveTracks } from './tracks.js';
import type { PlayClient } from './transport.js';

export function confirmPackage(actual: string, confirmed?: string) {
  if (actual !== confirmed)
    conflict(
      'CONFIRM_PACKAGE',
      'Explicit package confirmation is required.',
      `Review the preview and pass --confirm ${actual} to authorize this operation.`,
    );
}

type Options = {
  confirm?: string;
  allowProduction?: boolean;
  allowReplace?: boolean;
  expect?: string;
  expectDiff?: string;
};

export async function runEdit(
  client: PlayClient,
  mode: 'diff' | 'validate' | 'publish',
  plan: Plan,
  root: string,
  opts: Options = {},
) {
  const { packageName, planId, review } = plan;
  pin(planId, opts.expect);
  if (mode === 'publish') {
    confirmPackage(packageName, opts.confirm);
    if (plan.release && production(plan.release.track) && !opts.allowProduction)
      conflict(
        'PRODUCTION_GUARD',
        'Production changes require --allow-production.',
        'Check the track, release status and user fraction.',
      );
  }
  return withEdit(client, packageName, async (edit) => {
    const warnings = [...plan.warnings];
    const { plan: resolved, aliases } = await resolveTracks(edit, plan);
    const redirected = Object.keys(aliases).length > 0;
    for (const [id, actual] of Object.entries(aliases)) {
      warnings.push(
        'Google Play lists ' +
          actual +
          ' in place of ' +
          id +
          '. Check the resolved ID before submission.',
      );
    }
    const { actions, creating } = await testingActions(edit, resolved);
    actions.push(...(await storeActions(edit, plan, root)));
    if (resolved.release)
      actions.push(...(await releaseActions(edit, root, resolved.release, creating, warnings)));
    const changes = actions.map((a) => a.change);
    const diffId = digest({ planId, changes, aliases });
    pin(diffId, opts.expectDiff, 'diffId');
    const replacements = changes.filter((c) => c.replace).map((c) => c.target);
    const requires = [...plan.requires];
    if (replacements.length) requires.push('--allow-replace');
    if (redirected && actions.length) requires.push('--expect-diff ' + diffId);
    const result = {
      packageName,
      planId,
      diffId,
      review,
      requires,
      changes,
      warnings,
      editId: edit.id,
      track: resolved.release?.track,
      ...(redirected ? { trackAliases: aliases } : {}),
      versionCodes: plan.release?.body.versionCodes,
      committed: false,
    };
    if (mode === 'diff') return { ...result, state: 'previewed' };
    if (mode === 'publish' && redirected && actions.length && !opts.expectDiff)
      conflict(
        'TRACK_ALIAS_GUARD',
        'The selected internal track has another ID on Google Play.',
        'Check diff and use the actual track ID, or pin the reviewed --expect-diff.',
        { trackAliases: aliases, diffId },
      );
    if (mode === 'publish' && replacements.length && !opts.allowReplace)
      conflict(
        'REPLACE_GUARD',
        'This change replaces existing assets, tester access or an active release.',
        'Review diff, then use --allow-replace and --expect-diff with the reviewed diffId.',
        { replacements, diffId },
      );
    if (mode === 'publish' && !actions.length) return { ...result, state: 'unchanged' };
    for (const { change, apply } of actions) {
      try {
        await apply();
      } catch (error) {
        const failure = asError(error);
        failure.details = { ...failure.details, step: change.operation, target: change.target };
        throw failure;
      }
    }
    await edit.validate();
    if (mode === 'validate') return { ...result, state: 'validated' };
    await edit.commit(review);
    return { ...result, state: 'committed', committed: true };
  });
}
