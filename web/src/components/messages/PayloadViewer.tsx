import { useMemo, useState } from "react";
import { Check, ChevronDown, Copy } from "lucide-react";
import { cn, copyText } from "@/utils";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import { Button } from "@/components/ui/button";

/**
 * JSON payload viewer: lightweight custom syntax highlighting (no heavy
 * highlighter dependency), collapsed by default, with copy-to-clipboard.
 * The payload is machine-facing metadata, so it stays out of the way unless
 * the reader explicitly expands it.
 */

type Token = { text: string; cls: string };

function highlight(json: string): Token[] {
  // Order matters: strings first, then keys handled by their trailing colon,
  // then literals, numbers, punctuation.
  const re = /("(?:[^"\\]|\\.)*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)|([{}[\],:])|(\s+)/g;
  const tokens: Token[] = [];
  let match: RegExpExecArray | null;
  let plain = "";
  const flush = () => {
    if (plain) {
      tokens.push({ text: plain, cls: "" });
      plain = "";
    }
  };
  while ((match = re.exec(json)) !== null) {
    if (match[1] !== undefined) {
      flush();
      tokens.push({ text: match[1], cls: match[2] ? "tk-key" : "tk-str" });
      if (match[2]) tokens.push({ text: match[2], cls: "tk-pun" });
    } else if (match[3] !== undefined) {
      flush();
      tokens.push({ text: match[3], cls: "tk-lit" });
    } else if (match[4] !== undefined) {
      flush();
      tokens.push({ text: match[4], cls: "tk-num" });
    } else if (match[5] !== undefined) {
      flush();
      tokens.push({ text: match[5], cls: "tk-pun" });
    } else {
      plain += match[0];
    }
  }
  flush();
  return tokens;
}

export function PayloadViewer({ payload, messageId }: { payload: Record<string, unknown>; messageId: string }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const json = useMemo(() => JSON.stringify(payload, null, 2), [payload]);
  const tokens = useMemo(() => highlight(json), [json]);
  const lines = json.split("\n").length;

  const copy = async () => {
    const ok = await copyText(json);
    if (ok) {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
      toast(t("toast.payloadCopied"));
    } else {
      toast(t("toast.clipboardUnavailable"), { tone: "error" });
    }
  };

  const copyId = async () => {
    const ok = await copyText(messageId);
    toast(ok ? t("toast.idCopied") : t("toast.copyFailed"), ok ? undefined : { tone: "error" });
  };

  return (
    <section aria-label={t("payload.label")} className="rounded-lg border border-line bg-surface-muted/40">
      <header className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 px-3 py-2">
        <button
          onClick={() => setOpen((v) => !v)}
          className="flex min-w-0 items-center gap-1.5 whitespace-nowrap text-[12.5px] font-medium text-ink-secondary hover:text-ink"
          aria-expanded={open}
        >
          <ChevronDown className={cn("size-3.5 transition-transform duration-150", !open && "-rotate-90")} />
          {open ? t("payload.label") : t("payload.show")}
          {open ? (
            <span className="text-[11px] font-normal text-ink-tertiary">{t("payload.jsonLines", { n: lines })}</span>
          ) : null}
        </button>
        <div className="flex min-w-0 items-center gap-1">
          <Button variant="ghost" size="sm" onClick={copyId} title={t("detail.copyIdTitle")} className="min-w-0">
            <span className="max-w-32 truncate font-mono text-[11px]">{messageId}</span>
          </Button>
          {open ? (
            <Button variant="ghost" size="sm" onClick={copy} aria-label={t("payload.copyJson")} className="shrink-0">
              {copied ? <Check className="size-3.5 text-success" /> : <Copy className="size-3.5" />}
              {copied ? t("common.copied") : t("common.copy")}
            </Button>
          ) : null}
        </div>
      </header>
      {open && (
        <pre className="payload-code max-h-72 overflow-auto border-t border-line px-3 py-2.5 font-mono text-[12px] leading-[1.55]">
          <code>
            {tokens.map((tk, i) => (
              <span key={i} className={tk.cls}>
                {tk.text}
              </span>
            ))}
          </code>
        </pre>
      )}
    </section>
  );
}
