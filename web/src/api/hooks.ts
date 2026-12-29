import { useMutation, useQuery, useInfiniteQuery, useQueryClient, type UseMutationResult, type QueryClient } from "@tanstack/react-query";
import { getStats } from "@/api/stats";
type Stats = Awaited<ReturnType<typeof getStats>>;
import {
  createReply,
  deleteMessage,
  getMessage,
  listMessages,
  listReplies,
  listTags,
  markAllMessagesRead,
  updateMessage,
  type MarkAllReadInput,
  type Reply,
  type UpdateMessageInput,
} from "@/api/messages";
import { createChannel, deleteChannel, getChannel, listChannels, mergeChannel, updateChannel } from "@/api/channels";
import {
  createChannelToken,
  listChannelTokens,
  revokeChannelToken,
  rotateChannelToken,
} from "@/api/channelTokens";
import {
  createChannelDestination,
  deleteChannelDestination,
  listChannelDestinations,
  testChannelDestination,
  updateChannelDestination,
} from "@/api/channelDestinations";
import {
  detectPlatform,
  getInstallationId,
  listDevices,
  registerDevice,
  revokeDevice,
  testDevice,
  updateDevice,
} from "@/api/devices";
import {
  deletePushSubscription,
  getVapidPublicKey,
  listPushSubscriptions,
  upsertPushSubscription,
} from "@/api/push";
import { getSettings, updateSettings } from "@/api/settings";
import type {
  Channel,
  ChannelDestination,
  ChannelToken,
  CreateChannelDestinationRequest,
  CreateChannelRequest,
  CreateChannelTokenRequest,
  Device,
  MergeChannelRequest,
  Message,
  MessageListParams,
  PushSubscriptionResource,
  SettingsResource,
  UpdateChannelDestinationRequest,
  UpdateChannelRequest,
  UpdateDeviceRequest,
  UpdateSettingsRequest,
} from "@/api/types";

/**
 * Server-state hooks. REST is authoritative; the WebSocket layer only
 * invalidates these caches (plus targeted optimistic writes here).
 */

export const queryKeys = {
  stats: ["stats"] as const,
  tags: (channel?: string) => ["tags", channel ?? "all"] as const,
  messages: (params: MessageListParams) => ["messages", params] as const,
  message: (id: string) => ["message", id] as const,
  replies: (id: string) => ["message", id, "replies"] as const,
  channels: ["channels"] as const,
  channel: (id: string) => ["channel", id] as const,
  channelTokens: (id: string) => ["channel", id, "tokens"] as const,
  channelDestinations: (id: string) => ["channel", id, "destinations"] as const,
  devices: ["devices"] as const,
  pushSubscriptions: ["push", "subscriptions"] as const,
  vapidKey: ["push", "vapid"] as const,
  settings: ["settings"] as const,
};

function invalidateChannel(qc: QueryClient, channelId: string) {
  void qc.invalidateQueries({ queryKey: queryKeys.channel(channelId) });
  void qc.invalidateQueries({ queryKey: queryKeys.channelTokens(channelId) });
  void qc.invalidateQueries({ queryKey: queryKeys.channelDestinations(channelId) });
  void qc.invalidateQueries({ queryKey: queryKeys.channels });
}

/* ---------------------------------- stats --------------------------------- */

export function useStats() {
  return useQuery({ queryKey: queryKeys.stats, queryFn: getStats });
}

export function useTags(channel?: string) {
  return useQuery({
    queryKey: queryKeys.tags(channel),
    queryFn: () => listTags(channel),
  });
}

/* --------------------------------- messages -------------------------------- */

/**
 * Cursor-paginated message list. The cursor is opaque; changing filters swaps
 * the queryKey, which resets pagination. Order is created_at DESC, id DESC.
 */
export function useMessagesPage(params: MessageListParams, options?: { enabled?: boolean }) {
  return useInfiniteQuery({
    queryKey: queryKeys.messages(params),
    queryFn: ({ pageParam }) => listMessages({ ...params, cursor: pageParam }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) =>
      lastPage.meta.has_more && lastPage.meta.next_cursor ? lastPage.meta.next_cursor : undefined,
    placeholderData: (prev) => prev,
    enabled: options?.enabled ?? true,
  });
}

export function useMessage(id: string | null) {
  return useQuery({
    queryKey: queryKeys.message(id ?? ""),
    queryFn: () => getMessage(id!),
    enabled: !!id,
  });
}

/** Global (cross-device) state change: status / starred. */
export function useUpdateMessage(): UseMutationResult<Message, Error, { id: string; input: UpdateMessageInput }> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }) => updateMessage(id, input),
    onMutate: async ({ id, input }) => {
      await Promise.all([
        qc.cancelQueries({ queryKey: ["messages"] }),
        qc.cancelQueries({ queryKey: queryKeys.message(id) }),
        qc.cancelQueries({ queryKey: queryKeys.stats }),
      ]);

      const prevLists = qc.getQueriesData<{ pages: { data: Message[] }[]; pageParams: unknown[] }>({
        queryKey: ["messages"],
      });
      const prevDetail = qc.getQueryData<Message>(queryKeys.message(id));
      const prevStats = qc.getQueryData<Stats>(queryKeys.stats);

      // Locate existing message from detail cache or any loaded list page so
      // we can seed queryKeys.message(id) and avoid a detail spinner flash
      // when status transitions move the item out of the current filtered view.
      let existing = prevDetail;
      if (!existing) {
        for (const [, list] of prevLists) {
          for (const page of list?.pages ?? []) {
            const found = page.data.find((m) => m.id === id);
            if (found) {
              existing = found;
              break;
            }
          }
          if (existing) break;
        }
      }

      const apply = (m: Message | undefined): Message | undefined => {
        if (!m || m.id !== id) return m;
        const next = { ...m, ...input };
        if (input.status === "read" && !m.read_at) next.read_at = new Date().toISOString();
        if (input.status === "unread") next.read_at = null;
        if (input.status === "archived" && !m.archived_at) next.archived_at = new Date().toISOString();
        if (input.status === "unread" || input.status === "read") next.archived_at = null;
        return next;
      };

      const optimistic = apply(existing);
      if (optimistic) {
        qc.setQueryData<Message>(queryKeys.message(id), optimistic);
      }

      qc.setQueriesData<{ pages: { data: Message[] }[]; pageParams: unknown[] }>(
        { queryKey: ["messages"] },
        (infinite) => {
          if (!infinite) return infinite;
          return {
            ...infinite,
            pages: infinite.pages.map((page) => ({
              ...page,
              data: page.data.map((m) => apply(m) ?? m),
            })),
          };
        },
      );

      if (prevStats && existing && input.status && input.status !== existing.status) {
        const delta =
          existing.status === "unread" && input.status !== "unread"
            ? -1
            : existing.status !== "unread" && input.status === "unread"
              ? 1
              : 0;
        if (delta !== 0) {
          qc.setQueryData<Stats>(queryKeys.stats, {
            ...prevStats,
            unread: Math.max(0, prevStats.unread + delta),
          });
        }
      }

      return { prevLists, prevDetail, prevStats, id };
    },
    onError: (_err, _vars, ctx) => {
      if (!ctx) return;
      for (const [key, data] of ctx.prevLists) {
        qc.setQueryData(key, data);
      }
      if (ctx.prevDetail !== undefined) {
        qc.setQueryData(queryKeys.message(ctx.id), ctx.prevDetail);
      }
      if (ctx.prevStats !== undefined) {
        qc.setQueryData(queryKeys.stats, ctx.prevStats);
      }
    },
    onSuccess: (updated) => {
      qc.setQueryData<Message>(queryKeys.message(updated.id), updated);
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["messages"] });
      void qc.invalidateQueries({ queryKey: queryKeys.stats });
    },
  });
}

export function useMarkAllRead(): UseMutationResult<{ updated: number }, Error, MarkAllReadInput | undefined> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input) => markAllMessagesRead(input),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["messages"] });
      void qc.invalidateQueries({ queryKey: queryKeys.stats });
    },
  });
}

export function useDeleteMessage(): UseMutationResult<void, Error, string> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id) => deleteMessage(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["messages"] });
      void qc.invalidateQueries({ queryKey: queryKeys.stats });
    },
  });
}

/* --------------------------------- replies -------------------------------- */

/** Thread replies of one message, ascending; WS `message.replied` revalidates. */
export function useReplies(messageId: string | null) {
  return useInfiniteQuery({
    queryKey: queryKeys.replies(messageId ?? ""),
    queryFn: ({ pageParam }) => listReplies(messageId!, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) =>
      lastPage.meta.has_more && lastPage.meta.next_cursor ? lastPage.meta.next_cursor : undefined,
    enabled: !!messageId,
  });
}

export function useCreateReply(): UseMutationResult<Reply, Error, { messageId: string; body: string }> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ messageId, body }) => createReply(messageId, body),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["messages"] });
      void qc.invalidateQueries({ queryKey: queryKeys.stats });
    },
  });
}

/* --------------------------------- channels -------------------------------- */

export function useChannels() {
  return useQuery({ queryKey: queryKeys.channels, queryFn: listChannels });
}

export function useChannel(id: string | null) {
  return useQuery({
    queryKey: queryKeys.channel(id ?? ""),
    queryFn: () => getChannel(id!),
    enabled: !!id,
  });
}

export function useCreateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: CreateChannelRequest) => createChannel(input),
    onSuccess: (detail) => {
      qc.setQueryData<Channel[]>(queryKeys.channels, (old) =>
        old ? [detail.channel, ...old.filter((c) => c.id !== detail.channel.id)] : [detail.channel],
      );
      qc.setQueryData(queryKeys.channel(detail.channel.id), detail);
    },
  });
}

export function useUpdateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: UpdateChannelRequest }) => updateChannel(id, input),
    onSuccess: (detail) => {
      qc.setQueryData<Channel[]>(queryKeys.channels, (old) =>
        old?.map((c) => (c.id === detail.channel.id ? detail.channel : c)),
      );
      qc.setQueryData(queryKeys.channel(detail.channel.id), detail);
    },
  });
}

export function useDeleteChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: deleteChannel,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.channels });
      void qc.invalidateQueries({ queryKey: ["messages"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: queryKeys.settings });
    },
  });
}

export function useMergeChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: MergeChannelRequest }) => mergeChannel(id, input),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.channels });
      void qc.invalidateQueries({ queryKey: ["messages"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: queryKeys.stats });
      void qc.invalidateQueries({ queryKey: queryKeys.settings });
    },
  });
}

/* ------------------------------ channel tokens ----------------------------- */

export function useChannelTokens(channelId: string | null) {
  return useQuery({
    queryKey: queryKeys.channelTokens(channelId ?? ""),
    queryFn: () => listChannelTokens(channelId!),
    enabled: !!channelId,
  });
}

export function useCreateChannelToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelId, input }: { channelId: string; input?: CreateChannelTokenRequest }) =>
      createChannelToken(channelId, input),
    onSuccess: (_, vars) => invalidateChannel(qc, vars.channelId),
  });
}

export function useRevokeChannelToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelId, tokenId }: { channelId: string; tokenId: string }) =>
      revokeChannelToken(channelId, tokenId),
    onSuccess: (_, vars) => invalidateChannel(qc, vars.channelId),
  });
}

export function useRotateChannelToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelId, tokenId }: { channelId: string; tokenId: string }) =>
      rotateChannelToken(channelId, tokenId),
    onSuccess: (_, vars) => invalidateChannel(qc, vars.channelId),
  });
}

/* --------------------------- channel destinations -------------------------- */

export function useChannelDestinations(channelId: string | null) {
  return useQuery({
    queryKey: queryKeys.channelDestinations(channelId ?? ""),
    queryFn: () => listChannelDestinations(channelId!),
    enabled: !!channelId,
  });
}

export function useCreateDestination() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelId, input }: { channelId: string; input: CreateChannelDestinationRequest }) =>
      createChannelDestination(channelId, input),
    onSuccess: (_, vars) => invalidateChannel(qc, vars.channelId),
  });
}

export function useUpdateDestination() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      channelId,
      destinationId,
      input,
    }: {
      channelId: string;
      destinationId: string;
      input: UpdateChannelDestinationRequest;
    }) => updateChannelDestination(channelId, destinationId, input),
    onSuccess: (_, vars) => invalidateChannel(qc, vars.channelId),
  });
}

export function useDeleteDestination() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelId, destinationId }: { channelId: string; destinationId: string }) =>
      deleteChannelDestination(channelId, destinationId),
    onSuccess: (_, vars) => invalidateChannel(qc, vars.channelId),
  });
}

export function useTestDestination(): UseMutationResult<
  { success: boolean; message: string },
  Error,
  { channelId: string; destinationId: string; payload?: { title?: string; body?: string; priority?: string } }
> {
  return useMutation({
    mutationFn: ({ channelId, destinationId, payload }) =>
      testChannelDestination(channelId, destinationId, payload),
  });
}

/* ---------------------------------- devices -------------------------------- */

export function useDevices() {
  return useQuery({ queryKey: queryKeys.devices, queryFn: listDevices });
}

/** Idempotently registers this browser as a device. */
export function useRegisterDevice() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      registerDevice({
        installation_id: getInstallationId(),
        name: `${browserLabel()} · Pulse Web`,
        platform: detectPlatform(),
        user_agent: navigator.userAgent.slice(0, 500),
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.devices }),
  });
}

export function useRevokeDevice() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: revokeDevice,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.devices });
      void qc.invalidateQueries({ queryKey: queryKeys.pushSubscriptions });
      void qc.invalidateQueries({ queryKey: queryKeys.channels });
    },
  });
}

export function useUpdateDevice() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: UpdateDeviceRequest }) => updateDevice(id, input),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.devices });
      void qc.invalidateQueries({ queryKey: queryKeys.channels });
    },
  });
}

export function useTestDevice() {
  return useMutation({
    mutationFn: (id: string) => testDevice(id),
  });
}

/* ------------------------------- push / web push --------------------------- */

export function usePushSubscriptions() {
  return useQuery({ queryKey: queryKeys.pushSubscriptions, queryFn: listPushSubscriptions });
}

export function useVapidPublicKey() {
  return useQuery({ queryKey: queryKeys.vapidKey, queryFn: getVapidPublicKey, staleTime: Infinity });
}

export function useUpsertPushSubscription() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ deviceId, subscription }: { deviceId: string; subscription: Parameters<typeof upsertPushSubscription>[1] }) =>
      upsertPushSubscription(deviceId, subscription),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.pushSubscriptions }),
  });
}

export function useDeletePushSubscription() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: deletePushSubscription,
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.pushSubscriptions }),
  });
}

/* --------------------------------- settings -------------------------------- */

export function useServerSettings() {
  return useQuery({ queryKey: queryKeys.settings, queryFn: getSettings });
}

export function useUpdateServerSettings(): UseMutationResult<SettingsResource, Error, UpdateSettingsRequest> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: updateSettings,
    onSuccess: (updated) => qc.setQueryData(queryKeys.settings, updated),
  });
}

/* --------------------------------- helpers --------------------------------- */

function browserLabel(): string {
  const ua = navigator.userAgent;
  if (/iPhone/.test(ua)) return "iPhone";
  if (/iPad/.test(ua)) return "iPad";
  if (/Android/.test(ua)) return "Android";
  if (/Edg\//.test(ua)) return "Edge";
  if (/Chrome\//.test(ua)) return "Chrome";
  if (/Safari\//.test(ua)) return "Safari";
  if (/Firefox\//.test(ua)) return "Firefox";
  return "Web";
}

export type { ChannelToken, ChannelDestination, Device, PushSubscriptionResource };
