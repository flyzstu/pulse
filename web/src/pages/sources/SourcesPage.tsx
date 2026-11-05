import { useState } from "react";
import { useNavigate } from "react-router";
import { Bot, Cpu, Inbox, Plus, Radio, Webhook, type LucideIcon } from "lucide-react";
import { PageHeader, PageBody } from "@/components/layout/PageHeader";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { ConfirmDialog, Modal } from "@/components/ui/primitives";
import { EmptyState } from "@/components/common/EmptyState";
import { SOURCE_TYPE_META } from "@/components/common/meta";
import {
  useCreateSource,
  useDeleteSource,
  useRotateSourceKey,
  useSources,
  useUpdateSource,
} from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { useInbox } from "@/stores/inbox";
import { useT } from "@/i18n";
import { timeAgo } from "@/utils";
import type { CreatedSource, Source as PulseSourceAlias, SourceType } from "@/api/types";

const TYPE_ICONS: Record<SourceType, LucideIcon> = {
  http: Webhook,
  websocket: Radio,
  agent: Bot,
  system: Cpu,
};

export function SourcesPage() {
  const t = useT();
  const navigate = useNavigate();
  const sources = useSources();
  const updateSource = useUpdateSource();
  const deleteSource = useDeleteSource();
  const rotateKey = useRotateSourceKey();

  const [editorOpen, setEditorOpen] = useState(false);
  const [disabling, setDisabling] = useState<PulseSourceAlias | null>(null);
  const [rotating, setRotating] = useState<PulseSourceAlias | null>(null);
  /** Plaintext key shown exactly once, straight from the contract response. */
  const [issuedKey, setIssuedKey] = useState<{ title: string; description: string; key: string } | null>(null);

  return (
    <PageBody>
      <PageHeader
        title={t("src.title")}
        description={t("src.desc")}
        action={
          <Button
            variant="primary"
            size="sm"
            onClick={() => setEditorOpen(true)}
          >
            <Plus className="size-3.5" /> {t("src.add")}
          </Button>
        }
      />

      <div className="mt-4 space-y-2.5">
        {sources.isLoading ? (
          <p className="py-8 text-center text-[13px] text-ink-tertiary">{t("list.loadingMore")}</p>
        ) : sources.isError ? (
          <EmptyState icon={<Webhook />} title={t("list.loadFailed")} />
        ) : (sources.data ?? []).length === 0 ? (
          <EmptyState
            icon={<Webhook />}
            title={t("src.none")}
            description={t("src.noneDesc")}
            action={
              <Button variant="primary" size="sm" onClick={() => setEditorOpen(true)}>
                <Plus className="size-3.5" /> {t("src.add")}
              </Button>
            }
          />
        ) : (
          (sources.data ?? []).map((source) => {
            const Icon = TYPE_ICONS[source.type];
            return (
              <div key={source.id} className="rounded-xl border border-line bg-surface p-4 shadow-card">
                <div className="flex items-start gap-3">
                  <span
                    className={`flex size-9 shrink-0 items-center justify-center rounded-lg border ${
                      source.enabled
                        ? "border-brand-soft-line bg-brand-soft text-brand"
                        : "border-line bg-surface-muted text-ink-tertiary"
                    }`}
                  >
                    <Icon className="size-4" />
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-[14px] font-semibold text-ink">{source.name}</span>
                      <Badge>{t(SOURCE_TYPE_META[source.type].key)}</Badge>
                      {source.enabled ? (
                        <Badge variant="success">{t("src.enabled")}</Badge>
                      ) : (
                        <Badge variant="neutral">{t("src.disabled")}</Badge>
                      )}
                      {source.key_prefix && (
                        <code className="rounded bg-surface-muted px-1.5 py-0.5 font-mono text-[11px] text-ink-tertiary">
                          {source.key_prefix}…
                        </code>
                      )}
                    </div>
                    {source.description ? (
                      <p className="mt-1 text-[12.5px] text-ink-secondary">{source.description}</p>
                    ) : null}
                    <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[12px] text-ink-tertiary">
                      <span>{t("src.lastSeen", { s: source.last_seen_at ? timeAgo(source.last_seen_at) : t("src.never") })}</span>
                      <span>{t("src.added", { s: timeAgo(source.created_at) })}</span>
                    </div>
                  </div>
                </div>
                <div className="mt-3 flex flex-wrap items-center justify-end gap-1.5">
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      useInbox.getState().setFilters({ sourceId: source.id });
                      navigate("/inbox");
                    }}
                  >
                    <Inbox className="size-3.5" /> {t("src.viewMessages")}
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => setRotating(source)}>
                    {t("src.rotate")}
                  </Button>
                  <Button
                    variant="subtle"
                    size="sm"
                    onClick={() =>
                      updateSource.mutate(
                        { id: source.id, input: { enabled: !source.enabled } },
                        {
                          onSuccess: () =>
                            toast(source.enabled ? t("toast.srcDisabled", { n: source.name }) : t("toast.srcEnabled", { n: source.name })),
                          onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
                        },
                      )
                    }
                  >
                    {source.enabled ? t("src.disable") : t("src.enable")}
                  </Button>
                  <Button variant="ghost" size="sm" className="hover:text-danger" onClick={() => setDisabling(source)}>
                    {t("common.delete")}
                  </Button>
                </div>
              </div>
            );
          })
        )}
      </div>

      <SourceEditor
        key={editorOpen ? "open" : "closed"}
        open={editorOpen}
        onOpenChange={setEditorOpen}
        onCreated={(created: CreatedSource) => {
          setEditorOpen(false);
          setIssuedKey({
            title: t("src.keyOnceTitle"),
            description: t("src.keyOnceDesc"),
            key: created.api_key,
          });
        }}
      />

      <ConfirmDialog
        open={!!rotating}
        onOpenChange={(v) => (v ? undefined : setRotating(null))}
        title={t("src.rotateConfirmTitle")}
        description={t("src.rotateConfirmDesc")}
        confirmLabel={t("src.rotateConfirm")}
        destructive
        onConfirm={() => {
          if (!rotating) return;
          rotateKey.mutate(rotating.id, {
            onSuccess: (result) => {
              setIssuedKey({
                title: t("src.keyRotateTitle"),
                description: t("src.keyRotateDesc"),
                key: result.api_key,
              });
            },
            onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
          });
        }}
      />

      {/* Contract: DELETE is a soft disable. */}
      <ConfirmDialog
        open={!!disabling}
        onOpenChange={(v) => (v ? undefined : setDisabling(null))}
        title={t("src.disableTitle", { n: disabling?.name ?? "" })}
        description={t("src.disableDesc")}
        confirmLabel={t("src.disableConfirm")}
        destructive
        onConfirm={() => {
          if (!disabling) return;
          deleteSource.mutate(disabling.id, {
            onSuccess: () => toast(t("toast.srcDisabled", { n: disabling.name })),
            onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
          });
        }}
      />

      {/* One-time plaintext key dialog. */}
      <Modal
        open={!!issuedKey}
        onOpenChange={(v) => (v ? undefined : setIssuedKey(null))}
        title={issuedKey?.title ?? ""}
        description={issuedKey?.description}
      >
        {issuedKey && (
          <div className="space-y-3">
            <div className="flex items-center gap-2 rounded-lg border border-warning/40 bg-warning-soft p-3">
              <code className="min-w-0 flex-1 break-all font-mono text-[12.5px] text-ink">{issuedKey.key}</code>
              <Button
                variant="secondary"
                size="sm"
                onClick={() =>
                  navigator.clipboard?.writeText(issuedKey.key).then(() => toast(t("toast.keyCopied")))
                }
              >
                {t("common.copy")}
              </Button>
            </div>
            <div className="flex justify-end">
              <Button variant="primary" onClick={() => setIssuedKey(null)}>
                {t("common.close")}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </PageBody>
  );
}

/* --------------------------------- editor --------------------------------- */

function SourceEditor({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  onCreated: (created: CreatedSource) => void;
}) {
  const t = useT();
  const createSource = useCreateSource();
  const [name, setName] = useState("");
  const [type, setType] = useState<SourceType>("http");
  const [description, setDescription] = useState("");

  return (
    <Modal open={open} onOpenChange={onOpenChange} title={t("src.addTitle")} description={t("src.addDesc")}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim()) return;
          createSource.mutate(
            { name: name.trim(), type, description: description.trim() || undefined },
            {
              onSuccess: (created) => {
                toast(t("toast.srcCreated", { n: created.name }));
                onCreated(created);
              },
              onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
            },
          );
        }}
      >
        <Field label={t("src.name")} htmlFor="src-name">
          <Input id="src-name" value={name} onChange={(e) => setName(e.target.value)} placeholder={t("src.namePh")} required maxLength={100} />
        </Field>

        <Field label={t("src.type")} htmlFor="src-type">
          <Select id="src-type" value={type} onChange={(e) => setType(e.target.value as SourceType)}>
            {(Object.keys(SOURCE_TYPE_META) as SourceType[]).map((value) => (
              <option key={value} value={value}>
                {t(SOURCE_TYPE_META[value].key)}
              </option>
            ))}
          </Select>
        </Field>

        <Field label={t("src.description")} htmlFor="src-desc">
          <Textarea id="src-desc" value={description} onChange={(e) => setDescription(e.target.value)} placeholder={t("src.descPh")} maxLength={500} />
        </Field>

        <div className="flex justify-end gap-2 pt-1">
          <Button variant="secondary" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button variant="primary" type="submit" disabled={!name.trim() || createSource.isPending}>
            {t("src.add")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
