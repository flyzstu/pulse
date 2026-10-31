import { requestData, request } from "./client";
import type { Schemas } from "./types";

export type SessionInfo = NonNullable<Schemas["SessionResponse"]["data"]>;

export function getSession(): Promise<SessionInfo> {
  return requestData<SessionInfo>("/api/v1/session");
}

export function logout(): Promise<void> {
  return request<void>("/api/v1/session", { method: "DELETE", empty: true });
}
