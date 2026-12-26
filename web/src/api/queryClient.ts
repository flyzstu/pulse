import { QueryClient } from "@tanstack/react-query";

export const queryClient = new QueryClient({
  defaultOptions: {
    // staleTime keeps resume-from-background from refetching every query at
    // once; the WebSocket (resume / replay / resync) keeps caches fresh.
    queries: { retry: 1, refetchOnWindowFocus: true, refetchOnReconnect: true, staleTime: 30_000 },
    mutations: { retry: 0 },
  },
});
