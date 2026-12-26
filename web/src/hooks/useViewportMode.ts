import { useEffect, useState } from "react";

export type ViewportMode = "mobile" | "tablet" | "desktop";

function resolve(): ViewportMode {
  const w = window.innerWidth;
  if (w < 768) return "mobile";
  if (w < 1024) return "tablet";
  return "desktop";
}

/** Reactive layout mode driven by the app's breakpoints (768 / 1024). */
export function useViewportMode(): ViewportMode {
  const [mode, setMode] = useState<ViewportMode>(resolve);
  useEffect(() => {
    const onResize = () => setMode(resolve());
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);
  return mode;
}
