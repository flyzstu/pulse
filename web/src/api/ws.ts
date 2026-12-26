/**
 * Realtime connection URL.
 *
 * Contract v1.2 (openapi.yaml paths /api/v1/ws + x-realtime): the WebSocket
 * endpoint is GET /api/v1/ws?ticket=<ticket> — ticket from
 * POST /api/v1/ws-ticket, single-use, TTL 60s. This module is the single
 * place where that URL lives; nothing else in the app touches WS URLs.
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
