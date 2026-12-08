import type { HealthResponse } from './types';

interface ErrorEnvelope {
  error?: {
    code?: string;
    message?: string;
  };
}

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }

  get isUnauthorized(): boolean {
    return this.status === 401;
  }

  get isServiceUnavailable(): boolean {
    return this.status === 503;
  }
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE';
  body?: unknown;
  headers?: Record<string, string>;
  signal?: AbortSignal;
}

export async function apiRequest<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { method = 'GET', body, headers = {}, signal } = options;
  const isFormData = typeof FormData !== 'undefined' && body instanceof FormData;

  const requestHeaders: Record<string, string> = {
    Accept: 'application/json',
    ...headers,
  };

  let encodedBody: BodyInit | undefined;
  if (body !== undefined) {
    if (isFormData) {
      // Let the browser set multipart/form-data with the exact boundary.
      encodedBody = body;
    } else {
      requestHeaders['Content-Type'] = 'application/json';
      encodedBody = JSON.stringify(body);
    }
  }

  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: requestHeaders,
    body: encodedBody,
    signal,
  });

  const text = await res.text();
  const payload = text ? safeParseJSON(text) : undefined;

  if (!res.ok) {
    const errObj = (payload as ErrorEnvelope | undefined)?.error;
    throw new ApiError(
      res.status,
      errObj?.code ?? `HTTP_${res.status}`,
      errObj?.message ?? res.statusText ?? 'Request failed',
    );
  }

  return payload as T;
}

export function apiGet<T>(path: string, signal?: AbortSignal): Promise<T> {
  return apiRequest<T>(path, { method: 'GET', signal });
}

export function apiPost<T>(
  path: string,
  body?: unknown,
  headers?: Record<string, string>,
): Promise<T> {
  return apiRequest<T>(path, { method: 'POST', body, headers });
}

export function apiPatch<T>(path: string, body: unknown): Promise<T> {
  return apiRequest<T>(path, { method: 'PATCH', body });
}

export function fetchHealth(signal?: AbortSignal): Promise<HealthResponse> {
  return apiGet<HealthResponse>('/api/health', signal);
}

function safeParseJSON(raw: string): unknown {
  try {
    return JSON.parse(raw);
  } catch {
    return undefined;
  }
}
