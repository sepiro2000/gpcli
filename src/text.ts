import { resolve } from 'node:path';
import { check } from './errors.js';
import { readText } from './files.js';
import { briefSchema, limits, type SourceText } from './schema.js';

export type ListingText = Partial<
  Record<'title' | 'shortDescription' | 'fullDescription' | 'video', string>
>;
export type ReleaseNote = { language: string; text: string };

function checked(value: string, key: keyof typeof limits, location: string) {
  const length = Array.from(value).length;
  check(
    value.trim().length > 0 && length <= limits[key],
    `${key} must have 1–${limits[key]} characters (got ${length}).`,
    location,
  );
  if (key === 'title' || key === 'shortDescription')
    check(!/[\r\n]/.test(value), `${key} must be a single line.`, location);
  check(
    !/-----BEGIN [A-Z ]*PRIVATE KEY-----|"(?:private_key|refresh_token|client_secret)"\s*:/.test(value),
    'Possible credential material found in store copy.',
    location,
  );
  return value;
}

export async function sourceText(
  root: string,
  source: SourceText,
  key: keyof typeof limits,
  location: string,
) {
  const content =
    typeof source === 'string'
      ? source
      : (await readText(resolve(root, source.file), 128 * 1024)).trimEnd();
  return checked(content.replace(/\r\n?/g, '\n'), key, location);
}

// A language-neutral renderer keeps the agent's facts and phrasing intact.
// No external model calls, invented claims or implicit translations.
export function compose(raw: unknown) {
  const input = briefSchema.parse(raw);
  const listings: Record<string, ListingText> = {};
  const releaseNotes: Record<string, string> = {};
  for (const [language, brief] of Object.entries(input)) {
    const features = brief.features.map((item) =>
      typeof item === 'string' ? `• ${item}` : `• ${item.name} — ${item.benefit}`,
    );
    const body = [brief.intro ?? brief.summary, features.join('\n'), brief.closing]
      .filter(Boolean)
      .join('\n\n');
    listings[language] = {
      title: checked(brief.title, 'title', language + '.title'),
      shortDescription: checked(brief.summary, 'shortDescription', language + '.summary'),
      fullDescription: checked(body, 'fullDescription', language + '.features'),
      ...(brief.video ? { video: brief.video } : {}),
    };
    if (brief.changes)
      releaseNotes[language] = checked(
        brief.changes.map((c) => '• ' + c).join('\n'),
        'releaseNotes',
        language + '.changes',
      );
  }
  return { listings, releaseNotes };
}
