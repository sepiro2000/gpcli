import { ZodError } from 'zod';

export const EXIT = {
  input: 2,
  auth: 3,
  conflict: 4,
  api: 5,
  transient: 6,
  uncertain: 7,
  internal: 1,
  interrupted: 130,
} as const;

export class CliError extends Error {
  constructor(
    public code: string,
    message: string,
    public exitCode: number = EXIT.input,
    public hint?: string,
    public details?: Record<string, unknown>,
  ) {
    super(message);
  }

  toJSON() {
    return {
      code: this.code,
      message: this.message,
      hint: this.hint,
      details: this.details,
      retryable: this.exitCode === EXIT.transient,
    };
  }
}

export function check(ok: unknown, message: string, path?: string, hint?: string): asserts ok {
  if (!ok) throw new CliError('INVALID_INPUT', message, EXIT.input, hint, path ? { path } : undefined);
}

export function conflict(
  code: string,
  message: string,
  hint?: string,
  details?: Record<string, unknown>,
): never {
  throw new CliError(code, message, EXIT.conflict, hint, details);
}

export function asError(error: unknown): CliError {
  if (error instanceof CliError) return error;
  if (error instanceof ZodError) {
    const issues = error.issues.slice(0, 50).map((i) => ({
      path: i.path.map(String).join('.') || '$',
      message: i.message,
    }));
    return new CliError(
      'INVALID_INPUT',
      'Input does not match the schema.',
      EXIT.input,
      'See gpcli schema and details.issues.',
      { issues },
    );
  }
  if (
    error instanceof Error &&
    'code' in error &&
    typeof error.code === 'string' &&
    /^E[A-Z]+$/.test(error.code)
  ) {
    return new CliError(
      'FILE_ERROR',
      'Could not access a local file.',
      EXIT.input,
      'Check the supplied paths, permissions and available space.',
      { reason: error.code, path: 'path' in error ? error.path : undefined },
    );
  }
  // An auth or HTTP exception may contain credentials, a signed URL, or the entire request body.
  return new CliError(
    'INTERNAL',
    'Unexpected local failure.',
    EXIT.internal,
    'Check gpcli version, node version and the manifest.',
  );
}

export function redact(message: string): string {
  for (const token of [process.env.GPCLI_ACCESS_TOKEN, process.env.GPCLI_CLOUD_ACCESS_TOKEN]) {
    if (token) message = message.replaceAll(token, '[redacted]');
  }
  return message
    .replace(
      /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)/g,
      '[redacted]',
    )
    .replace(
      /(Bearer\s+|(?:upload_id|access_token|refresh_token|client_secret|assertion)=)[^\s&"']+/gi,
      '$1[redacted]',
    )
    .replace(/\bya29\.[a-zA-Z0-9_.-]+/g, '[redacted]')
    .replace(/[\u0000-\u001f]/g, ' ')
    .slice(0, 1500);
}
