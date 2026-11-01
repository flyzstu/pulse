import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { registerSW } from "virtual:pwa-register";
import { Providers } from "@/app/providers";
import "@/styles/globals.css";

// PWA update flow: sw.ts uses skipWaiting + clientsClaim, so once an update
// is detected it activates immediately — we reload exactly once when it takes
// control (guarded: the first-ever-install controllerchange needs no reload).
// Installed PWAs (iOS) have no refresh UI and a resumed-from-background
// snapshot triggers no update check, so also check hourly and on foreground.
if ("serviceWorker" in navigator) {
  const hadController = navigator.serviceWorker.controller !== null;
  let refreshing = false;
  navigator.serviceWorker.addEventListener("controllerchange", () => {
    if (!hadController || refreshing) return;
    refreshing = true;
    window.location.reload();
  });
  registerSW({
    immediate: true,
    onRegisteredSW(_swUrl, registration) {
      if (!registration) return;
      const check = () => void registration.update().catch(() => undefined);
      check();
      window.setInterval(check, 60 * 60 * 1000);
      document.addEventListener("visibilitychange", () => {
        if (document.visibilityState === "visible") check();
      });
    },
  });
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Providers />
  </StrictMode>,
);
