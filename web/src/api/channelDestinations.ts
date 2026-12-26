import { requestData, request } from "./client";
import type {
  ChannelDestination,
  CreateChannelDestinationRequest,
  UpdateChannelDestinationRequest,
} from "./types";

export function listChannelDestinations(channelId: string): Promise<ChannelDestination[]> {
  return requestData<ChannelDestination[]>(`/api/v1/channels/${channelId}/destinations`);
}

export function createChannelDestination(
  channelId: string,
  input: CreateChannelDestinationRequest,
): Promise<ChannelDestination> {
  return requestData<ChannelDestination>(`/api/v1/channels/${channelId}/destinations`, {
    method: "POST",
    body: input,
  });
}

export function updateChannelDestination(
  channelId: string,
  destinationId: string,
  input: UpdateChannelDestinationRequest,
): Promise<ChannelDestination> {
  return requestData<ChannelDestination>(
    `/api/v1/channels/${channelId}/destinations/${destinationId}`,
    { method: "PATCH", body: input },
  );
}

export function deleteChannelDestination(channelId: string, destinationId: string): Promise<void> {
  return request<void>(`/api/v1/channels/${channelId}/destinations/${destinationId}`, {
    method: "DELETE",
    empty: true,
  });
}

export function testChannelDestination(
  channelId: string,
  destinationId: string,
  payload?: { title?: string; body?: string; priority?: string },
): Promise<{ success: boolean; message: string }> {
  return requestData<{ success: boolean; message: string }>(
    `/api/v1/channels/${channelId}/destinations/${destinationId}/test`,
    { method: "POST", body: payload ?? {} },
  );
}
