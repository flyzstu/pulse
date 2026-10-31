/**
 * Realtime connection URL.
 *
 * CONTRACT GAP: the OpenAPI document defines `POST /api/v1/ws-ticket` but
 * does not pin the WebSocket endpoint path or how the single-use ticket is
 * presented. This module is the single place where that assumption lives:
 *   wss(s)://<origin><base path>/api/v1/ws?ticket=<ticket>
 * If the server lands on a different path or header-based ticket exchange,
 * change it here — nothing else in the app touches WS URLs.
 */
import { apiBaseUrl } from "./client";

export function buildWebSocketUrl(ticket: string): string {
  const base = new URL(apiBaseUrl() || window.location.origin, window.location.origin);
  const wsProtocol = base.protocol === "https:" ? "wss:" : "ws:";
  const basePath = base.pathname.replace(/\/$/, "");
  const url = new URL("/api/v1/ws", `${wsProtocol}//${base.host}${basePath}`);
  url.searchParams.set("ticket", ticket);
  return url.toString();
}
