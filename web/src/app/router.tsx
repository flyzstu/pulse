import { lazy, Suspense } from "react";
import { createBrowserRouter, Navigate, useRouteError } from "react-router";
import { AppShell } from "@/components/layout/AppShell";
import { InboxPage } from "@/pages/inbox/InboxPage";
import { Spinner } from "@/components/ui/primitives";
import { Button } from "@/components/ui/button";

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
        <div className="flex h-full min-h-[240px] items-center justify-center text-ink-tertiary">
          <Spinner />
        </div>
      }
    >
      {children}
    </Suspense>
  );
}

function RouteErrorFallback() {
  const err = useRouteError();
  const message = err instanceof Error ? err.message : String(err ?? "");
  return (
    <div className="flex h-dvh items-center justify-center bg-bg px-6">
      <div className="w-full max-w-sm rounded-2xl border border-line bg-surface p-6 text-center shadow-card">
        <h1 className="text-lg font-semibold text-ink">页面加载出错</h1>
        {message ? (
          <p className="mt-1.5 break-words text-sm text-ink-secondary">{message}</p>
        ) : null}
        <div className="mt-4 flex justify-center gap-2">
          <Button variant="primary" size="sm" onClick={() => window.location.reload()}>
            重新加载
          </Button>
          <Button variant="secondary" size="sm" onClick={() => window.location.assign("/inbox")}>
            返回收件箱
          </Button>
        </div>
      </div>
    </div>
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
