import { requestData, request } from "./client";
import type { Channel, ChannelDetail, CreateChannelRequest, UpdateChannelRequest } from "./types";

export function listChannels(): Promise<Channel[]> {
  return requestData<Channel[]>("/api/v1/channels");
}

export function getChannel(id: string): Promise<ChannelDetail> {
  return requestData<ChannelDetail>(`/api/v1/channels/${id}`);
}

export function createChannel(input: CreateChannelRequest): Promise<ChannelDetail> {
  return requestData<ChannelDetail>("/api/v1/channels", { method: "POST", body: input });
}

export function updateChannel(id: string, input: UpdateChannelRequest): Promise<ChannelDetail> {
  return requestData<ChannelDetail>(`/api/v1/channels/${id}`, { method: "PATCH", body: input });
}

export function deleteChannel(id: string): Promise<void> {
  return request<void>(`/api/v1/channels/${id}`, { method: "DELETE", empty: true });
}
