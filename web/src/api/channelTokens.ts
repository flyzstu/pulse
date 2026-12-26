import { requestData, request } from "./client";
import type { ChannelToken, CreatedChannelToken, CreateChannelTokenRequest } from "./types";

export function listChannelTokens(channelId: string): Promise<ChannelToken[]> {
  return requestData<ChannelToken[]>(`/api/v1/channels/${channelId}/tokens`);
}

export function createChannelToken(
  channelId: string,
  input: CreateChannelTokenRequest = {},
): Promise<CreatedChannelToken> {
  return requestData<CreatedChannelToken>(`/api/v1/channels/${channelId}/tokens`, {
    method: "POST",
    body: input,
  });
}

export function revokeChannelToken(channelId: string, tokenId: string): Promise<void> {
  return request<void>(`/api/v1/channels/${channelId}/tokens/${tokenId}`, {
    method: "DELETE",
    empty: true,
  });
}

export function rotateChannelToken(channelId: string, tokenId: string): Promise<CreatedChannelToken> {
  return requestData<CreatedChannelToken>(`/api/v1/channels/${channelId}/tokens/${tokenId}/rotate`, {
    method: "POST",
  });
}
