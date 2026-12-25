import { lazy, Suspense } from "react";
import { createBrowserRouter, Navigate, useRouteError } from "react-router";
import { AppShell } from "@/components/layout/AppShell";
import { InboxPage } from "@/pages/inbox/InboxPage";
import { Spinner } from "@/components/ui/primitives";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

/**
 * Without an errorElement, a failed lazy-chunk load (deploy race with the
 * SW's cleanupOutdatedCaches, or a first-install weak network) bubbles to
 * react-router's default error page and replaces the whole app — no way
 * back on an installed PWA.
 */
function RouteErrorFallback() {
  const t = useT();
  const err = useRouteError();
  const message = err instanceof Error ? err.message : String(err ?? "");
  return (
    <div className="flex h-full flex-col items-center justify-center gap-2 px-6 text-center">
      <p className="text-title-md text-on-surface">{t("error.loadFailed")}</p>
      {message ? (
        <p className="max-w-72 break-words text-body-md text-on-surface-variant">{message}</p>
      ) : (
        <p className="max-w-72 text-body-md text-on-surface-variant">{t("error.retryHint")}</p>
      )}
      <Button variant="outlined" className="mt-2" onClick={() => window.location.reload()}>
        {t("common.retry")}
      </Button>
    </div>
  );
}

// Route-level code splitting: Inbox stays in the entry chunk (first screen);
// the rest load on first navigation. All chunks are SW-precached, so
// navigation hits the cache, not the network.
const OverviewPage = lazy(() =>
  import("@/pages/overview/OverviewPage").then((m) => ({ default: m.OverviewPage })),
);
const ChannelsPage = lazy(() =>
  import("@/pages/channels/ChannelsPage").then((m) => ({ default: m.ChannelsPage })),
);
const DevicesPage = lazy(() =>
  import("@/pages/devices/DevicesPage").then((m) => ({ default: m.DevicesPage })),
);
const SettingsPage = lazy(() =>
  import("@/pages/settings/SettingsPage").then((m) => ({ default: m.SettingsPage })),
);
function LazyRoute({ children }: { children: React.ReactNode }) {
  return (
    <Suspense
      fallback={
        <div className="flex h-full min-h-[240px] items-center justify-center text-on-surface-variant">
          <Spinner />
        </div>
      }
    >
      {children}
    </Suspense>
  );
}

export const router = createBrowserRouter([
  {
    path: "/",
    element: <AppShell />,
    errorElement: <RouteErrorFallback />,
    children: [
      { index: true, element: <Navigate to="/inbox" replace /> },
      { path: "inbox", element: <InboxPage /> },
      { path: "inbox/:messageId", element: <InboxPage /> },
      {
        path: "overview",
        element: (
          <LazyRoute>
            <OverviewPage />
          </LazyRoute>
        ),
      },
      {
        path: "channels",
        element: (
          <LazyRoute>
            <ChannelsPage />
          </LazyRoute>
        ),
      },
      {
        path: "devices",
        element: (
          <LazyRoute>
            <DevicesPage />
          </LazyRoute>
        ),
      },
      {
        path: "settings",
        element: (
          <LazyRoute>
            <SettingsPage />
          </LazyRoute>
        ),
      },
      { path: "*", element: <Navigate to="/inbox" replace /> },
    ],
  },
]);
