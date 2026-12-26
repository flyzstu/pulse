import { requestData, request } from "./client";
import type { Schemas } from "./types";

export type SessionInfo = NonNullable<Schemas["SessionResponse"]["data"]>;

/** Public auth bootstrap info: how this deployment signs users in. */
export interface AuthInfo {
  mode: "oidc" | "token";
  login_url: string;
}

export function getSession(): Promise<SessionInfo> {
  return requestData<SessionInfo>("/api/v1/session");
}

export function getAuthInfo(): Promise<AuthInfo> {
  return requestData<AuthInfo>("/api/v1/auth/info");
}

export function logout(): Promise<void> {
  return request<void>("/api/v1/session", { method: "DELETE", empty: true });
}
