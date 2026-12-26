/**
 * ensureServiceWorker: wait for the PWA service worker that vite-plugin-pwa
 * registers (injectManifest strategy → src/workers/sw.ts).
 */
export async function ensureServiceWorker(): Promise<ServiceWorkerRegistration | null> {
  if (!("serviceWorker" in navigator)) return null;
  try {
    return await navigator.serviceWorker.ready;
  } catch {
    return null;
  }
}
