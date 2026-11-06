import { useMutation, useQuery, useInfiniteQuery, useQueryClient, type UseMutationResult } from "@tanstack/react-query";
import { getStats } from "@/api/stats";
import {
  deleteMessage,
  getMessage,
  listMessages,
  updateMessage,
  type UpdateMessageInput,
} from "@/api/messages";
import {
  createChannel,
  deleteChannel,
  listChannels,
  updateChannel,
} from "@/api/channels";
import {
  createSource,
  deleteSource,
  listSources,
  rotateSourceKey,
  updateSource,
} from "@/api/sources";
import {
  detectPlatform,
  getInstallationId,
  listDevices,
  registerDevice,
  revokeDevice,
  updateDevice,
  getDeviceSubscriptions,
  updateDeviceSubscriptions,
  testDevice,
} from "@/api/devices";
import {
  deletePushSubscription,
  getVapidPublicKey,
  listPushSubscriptions,
  upsertPushSubscription,
} from "@/api/push";
import { getSettings, updateSettings } from "@/api/settings";
import {
  listDeliveryTargets,
  createDeliveryTarget,
  updateDeliveryTarget,
  deleteDeliveryTarget,
  testDeliveryTarget,
  type DeliveryTarget,
  type CreateDeliveryTargetInput,
  type UpdateDeliveryTargetInput,
} from "@/api/targets";
import type {
  Channel,
  Message,
  MessageListParams,
  PushSubscriptionResource,
  SettingsResource,
  Source,
  UpdateSettingsRequest,
} from "@/api/types";

/**
 * Server-state hooks. REST is authoritative; the WebSocket layer only
 * invalidates these caches (plus targeted optimistic writes here).
 */

export const queryKeys = {
  stats: ["stats"] as const,
  messages: (params: MessageListParams) => ["messages", params] as const,
  message: (id: string) => ["message", id] as const,
  sources: ["sources"] as const,
  channels: ["channels"] as const,
  devices: ["devices"] as const,
  pushSubscriptions: ["push", "subscriptions"] as const,
  vapidKey: ["push", "vapid"] as const,
  settings: ["settings"] as const,
  deliveryTargets: ["deliveryTargets"] as const,
  deviceSubscriptions: (id: string) => ["devices", id, "subscriptions"] as const,
};

/* ---------------------------------- stats --------------------------------- */

export function useStats() {
  return useQuery({ queryKey: queryKeys.stats, queryFn: getStats });
}

/* --------------------------------- messages -------------------------------- */

/**
 * Cursor-paginated message list (contract v1.2: the cursor is opaque and NOT
 * fingerprint-bound to filters; changing filters swaps the queryKey, which
 * resets pagination — never reuse a cursor across filter sets. Order is
 * created_at DESC, id DESC, enforced server-side).
 */
export function useMessagesPage(params: MessageListParams) {
  return useInfiniteQuery({
    queryKey: queryKeys.messages(params),
    queryFn: ({ pageParam }) => listMessages({ ...params, cursor: pageParam }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) =>
      lastPage.meta.has_more && lastPage.meta.next_cursor ? lastPage.meta.next_cursor : undefined,
    placeholderData: (prev) => prev,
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
    // Optimistic: reflect immediately, roll back on failure.
    onMutate: async ({ id, input }) => {
      const apply = (m: Message | undefined): Message | undefined => {
        if (!m || m.id !== id) return m;
        const next = { ...m, ...input };
        if (input.status === "read" && !m.read_at) next.read_at = new Date().toISOString();
        if (input.status === "archived" && !m.archived_at) next.archived_at = new Date().toISOString();
        if (input.status === "unread" || input.status === "read") next.archived_at = null;
        return next;
      };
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
      qc.setQueryData<Message>(queryKeys.message(id), (m) => (m ? apply(m) : m));
    },
    onSettled: () => {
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

/* ---------------------------------- sources -------------------------------- */

export function useSources() {
  return useQuery({ queryKey: queryKeys.sources, queryFn: listSources });
}

export function useCreateSource() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: createSource,
    onSuccess: (created) => {
      qc.setQueryData<Source[]>(queryKeys.sources, (old) =>
        old ? [created, ...old.filter((s) => s.id !== created.id)] : [created],
      );
    },
  });
}

export function useUpdateSource() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: Parameters<typeof updateSource>[1] }) => updateSource(id, input),
    onSuccess: (updated) => {
      qc.setQueryData<Source[]>(queryKeys.sources, (old) =>
        old?.map((s) => (s.id === updated.id ? updated : s)),
      );
    },
  });
}

export function useDeleteSource() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: deleteSource,
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.sources }),
  });
}

export function useRotateSourceKey() {
  return useMutation({ mutationFn: rotateSourceKey });
}

/* --------------------------------- channels -------------------------------- */

export function useChannels() {
  return useQuery({ queryKey: queryKeys.channels, queryFn: listChannels });
}

export function useCreateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: createChannel,
    onSuccess: (created) => {
      qc.setQueryData<Channel[]>(queryKeys.channels, (old) =>
        old ? [...old, created].sort((a, b) => a.slug.localeCompare(b.slug)) : [created],
      );
    },
  });
}

export function useUpdateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: Parameters<typeof updateChannel>[1] }) => updateChannel(id, input),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.channels });
      void qc.invalidateQueries({ queryKey: ["messages"] });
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
      void qc.invalidateQueries({ queryKey: queryKeys.settings });
    },
  });
}

/* ---------------------------------- devices -------------------------------- */

export function useDevices() {
  return useQuery({ queryKey: queryKeys.devices, queryFn: listDevices });
}

/** Idempotently registers this browser as a device (contract: session + installation id). */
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
    },
  });
}
export function useUpdateDevice() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: Parameters<typeof updateDevice>[1] }) =>
      updateDevice(id, input),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.devices });
    },
  });
}
export function useTestDevice() {
  return useMutation({
    mutationFn: (id: string) => testDevice(id),
  });
}


export function useDeviceSubscriptions(deviceId: string) {
  return useQuery({
    queryKey: queryKeys.deviceSubscriptions(deviceId),
    queryFn: () => getDeviceSubscriptions(deviceId),
    enabled: Boolean(deviceId),
  });
}

export function useUpdateDeviceSubscriptions() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      deviceId,
      input,
    }: {
      deviceId: string;
      input: Parameters<typeof updateDeviceSubscriptions>[1];
    }) => updateDeviceSubscriptions(deviceId, input),
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: queryKeys.deviceSubscriptions(vars.deviceId) });
    },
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

/* ---------------------------- delivery targets ---------------------------- */

export function useDeliveryTargets() {
  return useQuery({ queryKey: queryKeys.deliveryTargets, queryFn: listDeliveryTargets });
}

export function useCreateDeliveryTarget(): UseMutationResult<DeliveryTarget, Error, CreateDeliveryTargetInput> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: createDeliveryTarget,
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.deliveryTargets }),
  });
}

export function useUpdateDeliveryTarget(): UseMutationResult<DeliveryTarget, Error, { id: string; input: UpdateDeliveryTargetInput }> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }) => updateDeliveryTarget(id, input),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.deliveryTargets }),
  });
}

export function useDeleteDeliveryTarget(): UseMutationResult<void, Error, string> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: deleteDeliveryTarget,
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.deliveryTargets }),
  });
}

export function useTestDeliveryTarget(): UseMutationResult<{ success: boolean; message: string }, Error, { id: string; payload?: { title?: string; body?: string; priority?: string } }> {
  return useMutation({
    mutationFn: ({ id, payload }) => testDeliveryTarget(id, payload),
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

export type { PushSubscriptionResource };
