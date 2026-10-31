import { requestData, request } from "./client";
import type { Message, MessageListParams, MessagePage } from "./types";

export function listMessages(params: MessageListParams): Promise<MessagePage> {
  return request<MessagePage>("/api/v1/messages", { query: params as Record<string, string | number | boolean | undefined> });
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

export function deleteMessage(id: string): Promise<void> {
  return request<void>(`/api/v1/messages/${id}`, { method: "DELETE", empty: true });
}
