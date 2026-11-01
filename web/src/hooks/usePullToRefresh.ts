import { useCallback, useEffect, useRef, useState } from "react";

/**
 * Pull-to-refresh gesture for a scrollable container (mobile pattern).
 *
 * Attaches touch listeners to `containerRef`; when the user pulls down past
 * `threshold` px while already at scrollTop 0, calls `onRefresh` (a promise)
 * and shows a rubber-band spinner that snaps back on completion. Desktop
 * (no touch) and non-top positions are no-ops, so `overscroll-contain`
 * scroll chains keep working untouched.
 */
export function usePullToRefresh(containerRef: React.RefObject<HTMLElement | null>, onRefresh: () => Promise<unknown>, threshold = 64) {
  const [pullPx, setPullPx] = useState(0);
  const [refreshing, setRefreshing] = useState(false);
  const startY = useRef<number | null>(null);
  const pulling = useRef(false);

  const onTouchStart = useCallback((e: TouchEvent) => {
    if (refreshing) return;
    const el = containerRef.current;
    if (!el || el.scrollTop > 0) return;
    startY.current = e.touches[0].clientY;
    pulling.current = true;
  }, [containerRef, refreshing]);

  const onTouchMove = useCallback((e: TouchEvent) => {
    if (!pulling.current || startY.current === null || refreshing) return;
    const delta = e.touches[0].clientY - startY.current;
    if (delta <= 0) {
      setPullPx(0);
      return;
    }
    const el = containerRef.current;
    if (el && el.scrollTop > 0) {
      setPullPx(0);
      pulling.current = false;
      return;
    }
    // Rubber-band: diminishing returns past the threshold.
    const damp = delta < threshold ? delta : threshold + (delta - threshold) * 0.35;
    setPullPx(Math.min(damp, threshold * 1.6));
  }, [containerRef, refreshing, threshold]);

  const onTouchEnd = useCallback(() => {
    pulling.current = false;
    startY.current = null;
    setPullPx((current) => {
      if (current >= threshold) {
        setRefreshing(true);
        setPullPx(threshold * 0.6);
        void Promise.resolve(onRefresh())
          .catch(() => undefined)
          .finally(() => {
            setRefreshing(false);
            setPullPx(0);
          });
        return threshold * 0.6;
      }
      return 0;
    });
  }, [onRefresh, threshold]);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    el.addEventListener("touchstart", onTouchStart, { passive: true });
    el.addEventListener("touchmove", onTouchMove, { passive: true });
    el.addEventListener("touchend", onTouchEnd);
    el.addEventListener("touchcancel", onTouchEnd);
    return () => {
      el.removeEventListener("touchstart", onTouchStart);
      el.removeEventListener("touchmove", onTouchMove);
      el.removeEventListener("touchend", onTouchEnd);
      el.removeEventListener("touchcancel", onTouchEnd);
    };
  }, [containerRef, onTouchStart, onTouchMove, onTouchEnd]);

  return { pullPx, refreshing };
}
