import { setTimeout as sleep } from 'node:timers/promises';
import { cliVersion } from './commands.js';
import { CliError, EXIT, redact } from './errors.js';

const origin = 'https://androidpublisher.googleapis.com';
const hosts = new Set([
  'androidpublisher.googleapis.com',
  'www.googleapis.com',
  'content-androidpublisher.googleapis.com',
]);
const cloudHosts = new Set([
  'cloudresourcemanager.googleapis.com',
  'iam.googleapis.com',
  'serviceusage.googleapis.com',
]);
export const scope = 'https://www.googleapis.com/auth/androidpublisher';
const cloudScope = 'https://www.googleapis.com/auth/cloud-platform';
export const api = '/androidpublisher/v3/applications';
export const segment = (s: string) => {
  if (!s || s === '.' || s === '..')
    throw new CliError('INVALID_RESPONSE', 'Missing or invalid API resource identifier.', EXIT.api);
  return encodeURIComponent(s);
};

export function credentialSource() {
  return process.env.GPCLI_ACCESS_TOKEN
    ? 'GPCLI_ACCESS_TOKEN'
    : process.env.GOOGLE_APPLICATION_CREDENTIALS
      ? 'GOOGLE_APPLICATION_CREDENTIALS'
      : 'application-default';
}

function googleAuth(cloud = false) {
  let auth: import('google-auth-library').GoogleAuth | undefined;
  return async (): Promise<Record<string, string>> => {
    try {
      const supplied = cloud ? process.env.GPCLI_CLOUD_ACCESS_TOKEN : process.env.GPCLI_ACCESS_TOKEN;
      if (supplied) {
        if (/\s/.test(supplied)) throw new Error();
        return { authorization: 'Bearer ' + supplied };
      }
      if (!auth) {
        const { GoogleAuth } = await import('google-auth-library');
        auth = new GoogleAuth({ scopes: [cloud ? cloudScope : scope] });
      }
      const headers = await auth.getRequestHeaders(
        cloud ? 'https://cloudresourcemanager.googleapis.com' : origin,
      );
      const authorization = headers.get('authorization');
      const project = headers.get('x-goog-user-project');
      if (!authorization) throw new Error();
      return { authorization, ...(project ? { 'x-goog-user-project': project } : {}) };
    } catch {
      if (cloud)
        throw new CliError(
          'CLOUD_AUTH_FAILED',
          'Could not obtain Cloud setup credentials.',
          EXIT.auth,
          'Provide authorized ADC or GPCLI_CLOUD_ACCESS_TOKEN for cloud-platform.',
        );
      throw new CliError(
        'AUTH_FAILED',
        'Unable to obtain Google credentials.',
        EXIT.auth,
        'Set up trusted Application Default Credentials or supply GPCLI_ACCESS_TOKEN with the androidpublisher scope.',
        { source: credentialSource() },
      );
    }
  };
}

function apiError(
  status: number,
  output: unknown,
  operation: string,
  cloud: boolean,
  auth?: string,
): CliError {
  const data = (
    output as {
      error?: {
        message?: unknown;
        status?: unknown;
        errors?: { reason?: unknown }[];
        details?: { reason?: unknown }[];
      };
    } | null
  )?.error;
  const reason =
    (Array.isArray(data?.details) && data.details.find((d) => d?.reason)?.reason) ||
    data?.errors?.[0]?.reason ||
    data?.status;
  const token = auth?.replace(/^Bearer\s+/i, '');
  const safe = (value: string) => redact(token ? value.replaceAll(token, '[redacted]') : value);
  const details = {
    httpStatus: status,
    operation,
    reason: typeof reason === 'string' ? safe(reason) : undefined,
  };
  const message =
    typeof data?.message === 'string'
      ? safe(data.message)
      : `Google API request failed (HTTP ${status}).`;
  if (status === 401 || status === 403)
    return new CliError(
      'ACCESS_DENIED',
      message,
      EXIT.auth,
      cloud
        ? 'Check the Cloud project, cloud-platform scope and IAM permissions.'
        : 'Check token scope, API enablement, and the identity’s Play Console permissions.',
      details,
    );
  if (reason === 'CHANGES_ALREADY_IN_REVIEW')
    return new CliError(
      'IN_REVIEW',
      message,
      EXIT.conflict,
      'Wait for review to complete. gpcli will not cancel the pending review.',
      details,
    );
  if (status === 409 && (cloud || !operation.includes('/edits')))
    return new CliError(
      'RESOURCE_CONFLICT',
      message,
      EXIT.conflict,
      'Review the target identity and existing resources before retrying.',
      details,
    );
  if (status === 409 || /edit.*(expired|invalidated|deleted)/i.test(message))
    return new CliError(
      'EDIT_CONFLICT',
      message,
      EXIT.conflict,
      'Stop other publishers, check the Console state, and run diff again.',
      details,
    );
  if (status === 404)
    return new CliError(
      'NOT_FOUND',
      message,
      EXIT.api,
      cloud
        ? 'Check the Cloud project and service account ID.'
        : 'Check the package name, initial Console upload, track name and edit lifetime.',
      details,
    );
  if (status === 408 || status === 429 || status >= 500)
    return new CliError(
      'SERVICE_UNAVAILABLE',
      message,
      EXIT.transient,
      'Retry later with backoff.',
      details,
    );
  return new CliError(
    cloud ? 'CLOUD_REJECTED' : 'PLAY_REJECTED',
    message,
    EXIT.api,
    cloud
      ? 'Review the Cloud service and the indicated request.'
      : 'Review the Play Console requirements and the indicated request.',
    details,
  );
}

export function uncertain(error: unknown, action: string): never {
  if (
    error instanceof CliError &&
    (error.exitCode === EXIT.transient ||
      error.code === 'INVALID_RESPONSE' ||
      error.code === 'INTERRUPTED') &&
    error.details?.httpStatus !== 429
  ) {
    throw new CliError(
      'OUTCOME_UNKNOWN',
      `Google may have accepted ${action}. No automatic retry was attempted.`,
      EXIT.uncertain,
      'Check status and Play Console before trying again.',
      { action, cause: error.code },
    );
  }
  throw error;
}

export function retryable(error: unknown): error is CliError {
  return error instanceof CliError && error.exitCode === EXIT.transient;
}

type Request = {
  body?: BodyInit;
  headers?: Record<string, string>;
  resumable?: boolean;
  cleanup?: boolean;
  operation?: string;
};
type ResponseData = { status: number; headers: Headers; data: unknown };

export class PlayClient {
  static cloud(signal?: AbortSignal) {
    return new PlayClient(googleAuth(true), signal, fetch, undefined, true);
  }
  constructor(
    private credentials = googleAuth(),
    private signal?: AbortSignal,
    private fetcher: typeof fetch = fetch,
    readonly backoff = async (attempt: number) => {
      await sleep(1000 * 2 ** attempt + Math.floor(Math.random() * 500));
    },
    private cloud = false,
  ) {}

  async checkAuth() {
    await this.credentials();
  }

  async json<T = unknown>(
    method: string,
    path: string,
    body?: unknown,
    query: Record<string, string> = {},
  ): Promise<T> {
    const suffix = new URLSearchParams(query).toString();
    const result = await this.request(method, path + (suffix ? '?' + suffix : ''), {
      ...(body === undefined
        ? {}
        : {
            headers: { 'content-type': 'application/json; charset=utf-8' },
            body: JSON.stringify(body),
          }),
      cleanup: method === 'DELETE' && /\/edits\/[^/]+$/.test(path),
    });
    return result.data as T;
  }

  async request(method: string, target: string, options: Request = {}): Promise<ResponseData> {
    const url = new URL(target, origin);
    // Neither a redirect nor a malicious session Location may carry the token to another origin.
    const trusted = this.cloud
      ? cloudHosts.has(url.host) && url.pathname.startsWith('/v1/')
      : hosts.has(url.host) &&
        /^\/(?:resumable\/)?(?:upload\/)?androidpublisher\/v3\//.test(url.pathname);
    if (url.protocol !== 'https:' || !trusted || url.username || url.password) {
      throw new CliError('UNTRUSTED_ENDPOINT', 'Unexpected Google API destination.', EXIT.api);
    }
    const operation = options.operation ?? `${method} ${url.pathname}`;
    for (let attempt = 0; ; attempt++) {
      const headers = await this.credentials();
      const timeout = AbortSignal.timeout(options.cleanup ? 15000 : method === 'GET' ? 45000 : 300000);
      const signal = !options.cleanup && this.signal ? AbortSignal.any([this.signal, timeout]) : timeout;
      try {
        const response = await this.fetcher(url, {
          method,
          headers: {
            accept: 'application/json',
            'user-agent': 'gpcli/' + cliVersion,
            ...options.headers,
            ...headers,
          },
          body: options.body,
          redirect: 'manual',
          signal,
        });
        const text = await response.text();
        const resume = options.resumable && response.status === 308;
        let data: unknown = {};
        if (text && !resume) {
          try {
            data = JSON.parse(text);
          } catch {
            if (response.ok)
              throw new CliError(
                'INVALID_RESPONSE',
                'Google API returned invalid JSON.',
                EXIT.api,
                undefined,
                { operation },
              );
          }
        }
        if (!response.ok && !resume)
          throw apiError(response.status, data, operation, this.cloud, headers.authorization);
        return { data, headers: response.headers, status: response.status };
      } catch (cause) {
        if (!options.cleanup && this.signal?.aborted)
          throw new CliError('INTERRUPTED', 'Command interrupted.', EXIT.interrupted);
        const error =
          cause instanceof CliError
            ? cause
            : new CliError(
                'NETWORK',
                'Google API network error or timeout.',
                EXIT.transient,
                'Check network connectivity and retry.',
                { operation },
              );
        if (method !== 'GET' || attempt >= 3 || !retryable(error)) throw error;
        await this.backoff(attempt);
      }
    }
  }
}
