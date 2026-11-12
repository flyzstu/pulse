import { useMemo } from "react";
import { useInbox } from "@/stores/inbox";
import type { MessageListParams } from "@/api/types";

/**
 * REST query parameters for the current Inbox view + filters.
 * Memoized so the TanStack Query key stays stable across renders.
 */
export function useInboxParams(): MessageListParams {
  const view = useInbox((s) => s.view);
  const search = useInbox((s) => s.search);
  const channel = useInbox((s) => s.channel);
  const priority = useInbox((s) => s.priority);

  return useMemo(() => {
    const params: MessageListParams = { limit: 30 };
    if (view === "unread") params.status = "unread";
    if (view === "read") params.status = "read";
    if (view === "archived") params.status = "archived";
    if (view === "starred") params.starred = true;
    if (channel !== "all") params.channel = channel;
    if (priority !== "all") params.priority = priority as MessageListParams["priority"];
    const q = search.trim();
    if (q) params.q = q.slice(0, 200);
    return params;
  }, [view, search, channel, priority]);
}
