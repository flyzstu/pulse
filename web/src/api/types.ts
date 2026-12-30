import type { components } from "./generated/api";

/** Contract-derived resource types — never hand-edited to diverge from OpenAPI. */
export type Schemas = components["schemas"];

export type Message = Schemas["Message"] & { tags?: string[] };

export interface TagSummary {
  tag: string;
  total: number;
  unread: number;
}

export interface MergeChannelRequest {
  target_channel_id: string;
  add_tag?: string;
  move_tokens?: boolean;
  delete_source?: boolean;
}

export interface MergeChannelResult {
  source_channel_id: string;
  source_channel_slug: string;
  target_channel_id: string;
  target_channel_slug: string;
  moved_messages: number;
  moved_tokens: number;
  added_tag: string;
  source_deleted: boolean;
}
export type MessageStatus = Schemas["MessageStatus"];
export type Priority = Schemas["Priority"];
export type Channel = Schemas["Channel"];
export type ChannelDetail = Schemas["ChannelDetail"];
export type CreateChannelRequest = Schemas["CreateChannelRequest"];
export type UpdateChannelRequest = Schemas["UpdateChannelRequest"];
export type ChannelToken = Schemas["ChannelToken"];
export type CreatedChannelToken = Schemas["CreatedChannelToken"];
export type CreateChannelTokenRequest = Schemas["CreateChannelTokenRequest"];
export type ChannelDestination = Schemas["ChannelDestination"];
export type CreateChannelDestinationRequest = Schemas["CreateChannelDestinationRequest"];
export type UpdateChannelDestinationRequest = Schemas["UpdateChannelDestinationRequest"];
export type Device = Schemas["Device"] & { muted_tags?: string[] };
export type DevicePlatform = Schemas["RegisterDeviceRequest"]["platform"];
export type UpdateDeviceRequest = Schemas["UpdateDeviceRequest"] & { muted_tags?: string[] };
export type PushSubscriptionResource = Schemas["PushSubscription"];
export type Stats = Schemas["Stats"];
export type SettingsResource = Schemas["Settings"];
export type UpdateSettingsRequest = Schemas["UpdateSettingsRequest"];
export type ThemeMode = SettingsResource["theme"];
export type EventEnvelope = Schemas["EventEnvelope"];
export type PageMeta = Schemas["PageMeta"];

export interface MessageListParams {
  limit?: number;
  cursor?: string;
  status?: MessageStatus;
  priority?: Priority;
  channel?: string;
  tag?: string;
  starred?: boolean;
  q?: string;
}

export interface MessagePage {
  data: Message[];
  meta: PageMeta & {
    /** Present on /api/v1/events pages; absent on message pages. */
    latest_sequence?: number;
    through_sequence?: number;
  };
}

export interface EventPage {
  data: EventEnvelope[];
  meta: PageMeta & { latest_sequence: number; through_sequence: number };
}

/** Typed WebSocket frames (mirror of websocket-v1.schema.json $defs). */
export type WsClientFrame =
  | { type: "client.subscribe"; request_id: string; data: { channels: string[] } }
  | { type: "client.ping"; request_id: string; data: Record<string, never> }
  | { type: "client.resume"; request_id: string; data: { after_sequence: number } };

export interface WsServerConnected {
  type: "server.connected";
  data: {
    connection_id: string;
    heartbeat_interval_seconds: number;
    server_time: string;
    latest_sequence: number;
  };
}

export interface WsServerPong {
  type: "server.pong";
  request_id: string;
  data: { server_time: string };
}

export interface WsServerSubscribed {
  type: "server.subscribed";
  request_id: string;
  data: { channels: string[] };
}

export interface WsServerResumed {
  type: "server.resumed";
  request_id: string;
  data: {
    after_sequence: number;
    through_sequence: number;
    latest_sequence: number;
    has_more: boolean;
  };
}

export type WsEventType =
  | "message.created"
  | "message.updated"
  | "message.read"
  | "message.unread"
  | "message.starred"
  | "message.unstarred"
  | "message.archived"
  | "message.restored"
  | "message.deleted"
  | "device.updated"
  | "delivery.updated";

export interface WsServerEvent {
  type: WsEventType;
  id: string;
  version: number;
  occurred_at: string;
  sequence: number;
  aggregate: { type: string; id: string };
  data: Record<string, unknown>;
}

export interface WsServerResyncRequired {
  type: "server.resync_required";
  data: {
    reason: "cursor_expired" | "history_unavailable";
    requested_after_sequence: number;
    oldest_available_sequence: number;
    latest_sequence: number;
  };
}

export interface WsServerAck {
  type: "server.ack";
  request_id: string;
  data: { accepted: boolean } & Record<string, unknown>;
}

export interface WsServerError {
  type: "server.error";
  data: { code: string; message: string; retryable: boolean; request_id?: string | null };
}

export type WsServerFrame =
  | WsServerConnected
  | WsServerPong
  | WsServerSubscribed
  | WsServerResumed
  | WsServerEvent
  | WsServerResyncRequired
  | WsServerAck
  | WsServerError;
