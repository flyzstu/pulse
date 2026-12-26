import { cn } from "@/utils";

/** Pulse mark — a pulse waveform on a theme-driven primary tile, echoing the app icon. */
export function PulseLogo({ className }: { className?: string }) {
  return (
    <span
      className={cn(
        "inline-flex items-center justify-center rounded-[8px] bg-primary text-on-primary",
        className,
      )}
      aria-hidden
    >
      <svg viewBox="0 0 64 64" className="size-[72%]" fill="none">
        <path
          d="M12 32h10l5-13 8 25 5-12h12"
          stroke="currentColor"
          strokeWidth="6"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
    </span>
  );
}
