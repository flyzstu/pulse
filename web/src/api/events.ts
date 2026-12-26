import { requestData, request } from "./client";
import type { EventPage } from "./types";
export interface ReplayParams {
  after_sequence: number;
  through_sequence?: number;
  limit?: number;
}

/**
 * Replay persisted events in ascending sequence order.
 * HTTP 410 means the cursor has fallen out of retention → full resync.
 */
export async function replayEvents(params: ReplayParams): Promise<EventPage> {
  try {
    return await request<EventPage>("/api/v1/events", {
      query: {
        after_sequence: params.after_sequence,
        through_sequence: params.through_sequence,
        limit: params.limit ?? 200,
      },
    });
  } catch (e) {
    if (e instanceof Error && "status" in e && (e as { status: number }).status === 410) {
      const err = new EventCursorExpired("Event cursor expired (410)");
      throw err;
    }
    throw e;
  }
}

export class EventCursorExpired extends Error {
  name = "EventCursorExpired";
}

export interface WsTicket {
  ticket: string;
  expires_at: string;
}

/** Single-use, short-lived ticket for the realtime connection. */
export function createWebSocketTicket(): Promise<WsTicket> {
  return requestData<WsTicket>("/api/v1/ws-ticket", { method: "POST" });
}
