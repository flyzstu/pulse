import type { components } from "./generated/api";

/**
 * Unified API client.
 *
 * Contract: docs/contracts/pulse-contract-v1/openapi.yaml (v1.2)
 *  - Dashboard/session auth rides the HttpOnly `pulse_session` cookie
 *    (credentials: "include") — no tokens in JS.
 *  - CSRF (v1.2, double-submit): session establishment / GET /session set a
 *    non-HttpOnly `pulse_csrf` cookie; every state-changing request echoes it
 *    in the `X-CSRF-Token` header. Missing/mismatching → 400 `csrf_failed`.
 *  - Every request carries an `X-Request-ID`; server error envelopes return
 *    their own `request_id`, which we surface for support.
 */

const BASE_URL: string = import.meta.env.VITE_API_BASE_URL ?? "";

/** Configurable API origin (VITE_API_BASE_URL); empty means same-origin. */
export function apiBaseUrl(): string {
  return BASE_URL;
}

export class PulseApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly requestId: string | null;
  readonly details: Array<{ field?: string; reason?: string }> | null;
  /** `Retry-After` seconds on 429. */
  readonly retryAfterSeconds: number | null;

  constructor(status: number, code: string, message: string, requestId: string | null, details?: Array<{ field?: string; reason?: string }> | null, retryAfterSeconds?: number | null) {
    super(message);
    this.name = "PulseApiError";
    this.status = status;
    this.code = code;
    this.requestId = requestId;
    this.details = details ?? null;
    this.retryAfterSeconds = retryAfterSeconds ?? null;
  }

  get isAuthError() {
    return this.status === 401;
  }
}

export function isPulseApiError(e: unknown): e is PulseApiError {
  return e instanceof PulseApiError;
}

let onUnauthorized: (() => void) | null = null;

/** Registered by the session layer; flips the UI to the signed-out state. */
export function setUnauthorizedHandler(handler: (() => void) | null) {
  onUnauthorized = handler;
}

function requestId(): string {
  return crypto.randomUUID();
}

/** Read a cookie value (contract `pulse_csrf` is hex; decode defensively). */
function readCookie(name: string): string | null {
  const match = document.cookie.match(new RegExp(`(?:^|; )${name}=([^;]*)`));
  return match ? decodeURIComponent(match[1]) : null;
}

interface RequestOptions {
  method?: "GET" | "POST" | "PATCH" | "DELETE" | "PUT";
  query?: Record<string, string | number | boolean | undefined | null>;
  body?: unknown;
  /** Skip the JSON body parse (204 responses). */
  empty?: boolean;
}

export async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { method = "GET", query, body, empty = false } = options;

  const url = new URL(BASE_URL + path, window.location.origin);
  if (query) {
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== null && value !== "") {
        url.searchParams.set(key, String(value));
      }
    }
  }

  const headers: Record<string, string> = {
    "X-Request-ID": requestId(),
  };
  // v1.2 double-submit CSRF: echo `pulse_csrf` on every state-changing request.
  if (method !== "GET") {
    const csrf = readCookie("pulse_csrf");
    if (csrf) headers["X-CSRF-Token"] = csrf;
  }
  if (body !== undefined) headers["Content-Type"] = "application/json";

  let response: Response;
  try {
    response = await fetch(url.toString(), {
      method,
      headers,
      credentials: "include",
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    // Network-level failure: server unreachable, CORS, offline.
    throw new PulseApiError(0, "network_error", "The Pulse server could not be reached.", null);
  }

  if (response.status === 401) {
    onUnauthorized?.();
    throw await toApiError(response);
  }

  if (!response.ok) {
    throw await toApiError(response);
  }

  if (empty || response.status === 204) {
    return undefined as T;
  }
  return (await response.json()) as T;
}

async function toApiError(response: Response): Promise<PulseApiError> {
  const retryAfter = response.headers.get("Retry-After");
  let payload: components["schemas"]["ErrorResponse"] | null = null;
  try {
    payload = (await response.json()) as components["schemas"]["ErrorResponse"];
  } catch {
    // Non-JSON error body (proxy/html).
  }
  const err = payload?.error;
  return new PulseApiError(
    response.status,
    err?.code ?? `http_${response.status}`,
    err?.message ?? (response.statusText || "Request failed"),
    err?.request_id ?? null,
    err?.details ?? null,
    retryAfter ? Number(retryAfter) : null,
  );
}

/** Data envelopes: { data, meta? }. */
export async function requestData<T>(path: string, options?: RequestOptions): Promise<T> {
  const envelope = await request<{ data: T }>(path, options);
  return envelope.data;
}
