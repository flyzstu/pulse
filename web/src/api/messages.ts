import { requestData, request } from "./client";
import type { Message, MessageListParams, MessagePage, PageMeta, TagSummary } from "./types";

export function listMessages(params: MessageListParams): Promise<MessagePage> {
  return request<MessagePage>("/api/v1/messages", { query: params as Record<string, string | number | boolean | undefined> });
}

export function listTags(channel?: string): Promise<TagSummary[]> {
  return requestData<TagSummary[]>("/api/v1/tags", {
    query: channel ? { channel } : undefined,
  });
}

export function getMessage(id: string): Promise<Message> {
  return requestData<Message>(`/api/v1/messages/${id}`);
}

export interface UpdateMessageInput {
  status?: Message["status"];
  starred?: boolean;
}

export function updateMessage(id: string, input: UpdateMessageInput): Promise<Message> {
  return requestData<Message>(`/api/v1/messages/${id}`, { method: "PATCH", body: input });
}

export interface MarkAllReadInput {
  channel?: string;
  priority?: string;
  tag?: string;
}

export function markAllMessagesRead(input?: MarkAllReadInput): Promise<{ updated: number }> {
  return requestData<{ updated: number }>("/api/v1/messages/mark-all-read", {
    method: "POST",
    body: input ?? {},
  });
}

export function deleteMessage(id: string): Promise<void> {
  return request<void>(`/api/v1/messages/${id}`, { method: "DELETE", empty: true });
}

/* --------------------------------- replies -------------------------------- */

export interface Reply {
  id: string;
  message_id: string;
  author_kind: "agent" | "user";
  author_label: string;
  body: string;
  created_at: string;
}

export interface ReplyPage {
  data: Reply[];
  meta: PageMeta;
}

export function listReplies(messageId: string, cursor?: string): Promise<ReplyPage> {
  return request<ReplyPage>(`/api/v1/messages/${messageId}/replies`, {
    query: cursor ? { cursor } : undefined,
  });
}

export function createReply(messageId: string, body: string): Promise<Reply> {
  return requestData<Reply>(`/api/v1/messages/${messageId}/replies`, {
    method: "POST",
    body: { body },
  });
}
