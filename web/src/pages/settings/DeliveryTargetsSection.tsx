import { useState } from "react";
import { Check, Edit2, Plus, Send, Trash2 } from "lucide-react";
import { SectionCard, Modal, ConfirmDialog, SwitchRow } from "@/components/ui/primitives";
import { Button } from "@/components/ui/button";
import { Badge, PriorityDot } from "@/components/ui/badge";
import { Field, Input, Select, Textarea, Label } from "@/components/ui/input";
import {
  useDeliveryTargets,
  useCreateDeliveryTarget,
  useUpdateDeliveryTarget,
  useDeleteDeliveryTarget,
  useTestDeliveryTarget,
  useChannels,
} from "@/api/hooks";
import { toast } from "@/stores/toasts";
import { useT } from "@/i18n";
import type { DeliveryTarget, DeliveryTargetType } from "@/api/targets";
import type { Priority } from "@/api/types";
import { cn } from "@/utils";

const ALL_PRIORITIES: Priority[] = ["low", "normal", "high", "critical"];

export function DeliveryTargetsSection() {
  const t = useT();
  const { data: targets = [], isLoading } = useDeliveryTargets();
  const updateTarget = useUpdateDeliveryTarget();
  const deleteTarget = useDeleteDeliveryTarget();
  const testTarget = useTestDeliveryTarget();

  const [modalOpen, setModalOpen] = useState(false);
  const [editingTarget, setEditingTarget] = useState<DeliveryTarget | null>(null);
  const [deleteId, setDeleteId] = useState<string | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);

  const handleToggle = (target: DeliveryTarget) => {
    updateTarget.mutate(
      { id: target.id, input: { enabled: !target.enabled } },
      {
        onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
      },
    );
  };

  const handleTest = (target: DeliveryTarget) => {
    setTestingId(target.id);
    testTarget.mutate(
      { id: target.id },
      {
        onSuccess: (res) => toast(res.message || t("target.testSuccess")),
        onError: (err) => toast(t("target.testFailed", { err: err.message }), { tone: "error" }),
        onSettled: () => setTestingId(null),
      },
    );
  };

  return (
    <SectionCard
      title={t("set.deliveryTargets")}
      action={
        <Button
          variant="secondary"
          size="sm"
          onClick={() => {
            setEditingTarget(null);
            setModalOpen(true);
          }}
        >
          <Plus className="size-3.5" /> {t("target.add")}
        </Button>
      }
    >
      <p className="mb-3 text-[12px] text-ink-tertiary">{t("set.deliveryTargetsDesc")}</p>

      {isLoading ? (
        <div className="py-4 text-center text-xs text-ink-tertiary">...</div>
      ) : targets.length === 0 ? (
        <div className="rounded-lg border border-dashed border-line p-4 text-center text-xs text-ink-tertiary">
          {t("target.none")}
        </div>
      ) : (
        <div className="space-y-2.5">
          {targets.map((target) => (
            <div
              key={target.id}
              className={cn(
                "flex flex-col gap-2.5 rounded-lg border p-3 transition-colors sm:flex-row sm:items-center sm:justify-between",
                target.enabled ? "border-line bg-surface" : "border-line/60 bg-surface-muted/40 opacity-75",
              )}
            >
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex items-center gap-2">
                  <span className="text-[13px] font-semibold text-ink">{target.name}</span>
                  <Badge variant={target.type === "bark" ? "high" : target.type === "ntfy" ? "brand" : "neutral"}>
                    {target.type.toUpperCase()}
                  </Badge>
                  {!target.enabled && (
                    <span className="text-[11px] text-ink-tertiary">({t("common.delete")})</span>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-1.5 text-[11.5px] text-ink-secondary">
                  <span className="text-ink-tertiary">{t("target.priorities")}:</span>
                  {target.priorities.map((p) => (
                    <span key={p} className="inline-flex items-center gap-1 rounded bg-surface-muted px-1.5 py-0.5 text-[10.5px]">
                      <PriorityDot priority={p} label={p} />
                      {p}
                    </span>
                  ))}
                  <span className="text-ink-tertiary/70">·</span>
                  <span className="text-ink-tertiary">{t("target.channels")}:</span>
                  <span className="text-[11px] font-medium text-ink">
                    {target.channel_slugs.length === 0
                      ? t("target.allChannels")
                      : target.channel_slugs.join(", ")}
                  </span>
                </div>
              </div>

              <div className="flex shrink-0 items-center gap-1 sm:self-center">
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={testingId === target.id}
                  onClick={() => handleTest(target)}
                  title={t("target.test")}
                >
                  <Send className={cn("size-3.5", testingId === target.id && "animate-spin")} />
                  {testingId === target.id ? t("target.testing") : t("target.test")}
                </Button>

                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setEditingTarget(target);
                    setModalOpen(true);
                  }}
                  title={t("target.edit")}
                >
                  <Edit2 className="size-3.5" />
                </Button>

                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => setDeleteId(target.id)}
                  title={t("common.delete")}
                >
                  <Trash2 className="size-3.5 text-danger" />
                </Button>

                <button
                  type="button"
                  onClick={() => handleToggle(target)}
                  role="switch"
                  aria-checked={target.enabled}
                  className={cn(
                    "ml-1 relative inline-flex h-5 w-9 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none",
                    target.enabled ? "bg-brand" : "bg-line-strong",
                  )}
                >
                  <span
                    className={cn(
                      "pointer-events-none inline-block size-4 transform rounded-full bg-white shadow-sm ring-0 transition duration-200 ease-in-out",
                      target.enabled ? "translate-x-4" : "translate-x-0",
                    )}
                  />
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Add / Edit Modal */}
      <TargetModal
        open={modalOpen}
        onOpenChange={setModalOpen}
        initialData={editingTarget}
      />

      {/* Delete confirmation */}
      <ConfirmDialog
        open={deleteId !== null}
        onOpenChange={(open) => !open && setDeleteId(null)}
        title={t("target.deleteTitle", { n: targets.find((t) => t.id === deleteId)?.name ?? "" })}
        description={t("target.deleteDesc")}
        confirmLabel={t("common.delete")}
        destructive
        onConfirm={() => {
          if (deleteId) {
            deleteTarget.mutate(deleteId, {
              onSuccess: () => {
                toast(t("toast.deleted"));
                setDeleteId(null);
              },
              onError: () => toast(t("toast.actionFailed"), { tone: "error" }),
            });
          }
        }}
      />
    </SectionCard>
  );
}

function TargetModal({
  open,
  onOpenChange,
  initialData,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  initialData: DeliveryTarget | null;
}) {
  const t = useT();
  const channels = useChannels().data ?? [];
  const createTarget = useCreateDeliveryTarget();
  const updateTarget = useUpdateDeliveryTarget();

  const [name, setName] = useState("");
  const [type, setType] = useState<DeliveryTargetType>("bark");
  const [enabled, setEnabled] = useState(true);
  const [priorities, setPriorities] = useState<Priority[]>(ALL_PRIORITIES);
  const [selectedChannels, setSelectedChannels] = useState<string[]>([]);
  const [allChannels, setAllChannels] = useState(true);

  // Type-specific configs
  const [barkServer, setBarkServer] = useState("");
  const [barkKey, setBarkKey] = useState("");
  const [barkCall, setBarkCall] = useState(false);
  const [barkVolume, setBarkVolume] = useState<number>(10);
  const [barkSound, setBarkSound] = useState("");
  const [barkGroup, setBarkGroup] = useState("");

  const [ntfyServer, setNtfyServer] = useState("");
  const [ntfyTopic, setNtfyTopic] = useState("");
  const [ntfyToken, setNtfyToken] = useState("");

  const [webhookUrl, setWebhookUrl] = useState("");
  const [webhookHeaders, setWebhookHeaders] = useState("");

  const resetForm = () => {
    if (initialData) {
      setName(initialData.name);
      setType(initialData.type);
      setEnabled(initialData.enabled);
      setPriorities(initialData.priorities || ALL_PRIORITIES);
      setAllChannels(initialData.channel_slugs.length === 0);
      setSelectedChannels(initialData.channel_slugs || []);

      const cfg = initialData.config || {};
      if (initialData.type === "bark") {
        setBarkServer(cfg.server || "");
        setBarkKey(cfg.device_key || "");
        setBarkCall(Boolean(cfg.call));
        setBarkVolume(cfg.volume ?? 10);
        setBarkSound(cfg.sound || "");
        setBarkGroup(cfg.group || "");
      } else if (initialData.type === "ntfy") {
        setNtfyServer(cfg.server || "");
        setNtfyTopic(cfg.topic || "");
        setNtfyToken(cfg.token || "");
      } else if (initialData.type === "webhook") {
        setWebhookUrl(cfg.url || "");
        setWebhookHeaders(cfg.headers ? JSON.stringify(cfg.headers, null, 2) : "");
      }
    } else {
      setName("");
      setType("bark");
      setEnabled(true);
      setPriorities(ALL_PRIORITIES);
      setAllChannels(true);
      setSelectedChannels([]);
      setBarkServer("");
      setBarkKey("");
      setBarkCall(false);
      setBarkVolume(10);
      setBarkSound("");
      setBarkGroup("");
      setNtfyServer("");
      setNtfyTopic("");
      setNtfyToken("");
      setWebhookUrl("");
      setWebhookHeaders("");
    }
  };

  const handleOpenChange = (openState: boolean) => {
    if (openState) {
      resetForm();
    }
    onOpenChange(openState);
  };

  const togglePriority = (p: Priority) => {
    setPriorities((prev) =>
      prev.includes(p) ? prev.filter((item) => item !== p) : [...prev, p],
    );
  };

  const toggleChannel = (slug: string) => {
    setSelectedChannels((prev) =>
      prev.includes(slug) ? prev.filter((s) => s !== slug) : [...prev, slug],
    );
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;

    let config: Record<string, any> = {};
    if (type === "bark") {
      if (!barkKey.trim()) {
        toast("Bark Device Key is required", { tone: "error" });
        return;
      }
      config = {
        server: barkServer.trim() || undefined,
        device_key: barkKey.trim(),
        call: barkCall,
        volume: barkVolume,
        sound: barkSound.trim() || undefined,
        group: barkGroup.trim() || undefined,
      };
    } else if (type === "ntfy") {
      if (!ntfyTopic.trim()) {
        toast("ntfy Topic is required", { tone: "error" });
        return;
      }
      config = {
        server: ntfyServer.trim() || undefined,
        topic: ntfyTopic.trim(),
        token: ntfyToken.trim() || undefined,
      };
    } else if (type === "webhook") {
      if (!webhookUrl.trim()) {
        toast("Webhook URL is required", { tone: "error" });
        return;
      }
      let headers: Record<string, string> | undefined;
      if (webhookHeaders.trim()) {
        try {
          headers = JSON.parse(webhookHeaders.trim());
        } catch {
          toast("Webhook headers must be valid JSON", { tone: "error" });
          return;
        }
      }
      config = {
        url: webhookUrl.trim(),
        method: "POST",
        headers,
      };
    }

    const payload = {
      name: name.trim(),
      type,
      enabled,
      config,
      priorities,
      channel_slugs: allChannels ? [] : selectedChannels,
    };

    if (initialData) {
      updateTarget.mutate(
        { id: initialData.id, input: payload },
        {
          onSuccess: () => {
            toast(t("toast.chUpdated", { n: name.trim() }));
            onOpenChange(false);
          },
          onError: (err) => toast(err.message, { tone: "error" }),
        },
      );
    } else {
      createTarget.mutate(payload, {
        onSuccess: () => {
          toast(t("toast.chCreated", { n: name.trim() }));
          onOpenChange(false);
        },
        onError: (err) => toast(err.message, { tone: "error" }),
      });
    }
  };

  return (
    <Modal
      open={open}
      onOpenChange={handleOpenChange}
      title={initialData ? t("target.edit") : t("target.add")}
      wide
    >
      <form onSubmit={handleSubmit} className="space-y-4 px-5 pb-5">
        <Field label={t("target.name")}>
          <Input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="e.g. My iPhone (Bark), Team Alerts (ntfy)"
            required
          />
        </Field>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <Field label={t("target.type")}>
            <Select
              value={type}
              disabled={initialData !== null}
              onChange={(e) => setType(e.target.value as DeliveryTargetType)}
            >
              <option value="bark">Bark (iOS 强提醒 / 穿透静音)</option>
              <option value="ntfy">ntfy (多端轻量 / 开源)</option>
              <option value="webhook">Generic Webhook</option>
            </Select>
          </Field>

          <div className="flex items-center pt-6">
            <label className="flex cursor-pointer items-center gap-2 text-[13px] text-ink">
              <input
                type="checkbox"
                checked={enabled}
                onChange={(e) => setEnabled(e.target.checked)}
                className="size-4 rounded border-line-strong text-brand focus:ring-brand"
              />
              {t("target.enabled")}
            </label>
          </div>
        </div>

        {/* Dynamic configuration according to type */}
        <div className="rounded-lg border border-line bg-surface-muted/30 p-3.5 space-y-3">
          <h4 className="text-[12.5px] font-semibold text-ink uppercase tracking-wide">
            {type.toUpperCase()} 配置
          </h4>

          {type === "bark" && (
            <>
              <Field label={t("target.barkKey")}>
                <Input
                  value={barkKey}
                  onChange={(e) => setBarkKey(e.target.value)}
                  placeholder="e.g. bX83kdf9..."
                  required
                />
              </Field>
              <Field label={t("target.barkServer")}>
                <Input
                  value={barkServer}
                  onChange={(e) => setBarkServer(e.target.value)}
                  placeholder="https://api.day.app (默认官方服务器)"
                />
              </Field>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <Field label={t("target.barkVolume")}>
                  <Input
                    type="number"
                    min={0}
                    max={10}
                    value={barkVolume}
                    onChange={(e) => setBarkVolume(parseInt(e.target.value) || 0)}
                  />
                </Field>
                <Field label="分组 Group (可选)">
                  <Input
                    value={barkGroup}
                    onChange={(e) => setBarkGroup(e.target.value)}
                    placeholder="默认当前频道"
                  />
                </Field>
              </div>
              <SwitchRow
                label={t("target.barkCall")}
                description={t("target.barkCallDesc")}
                checked={barkCall}
                onCheckedChange={setBarkCall}
              />
            </>
          )}

          {type === "ntfy" && (
            <>
              <Field label={t("target.ntfyTopic")}>
                <Input
                  value={ntfyTopic}
                  onChange={(e) => setNtfyTopic(e.target.value)}
                  placeholder="e.g. pulse-alerts-private"
                  required
                />
              </Field>
              <Field label={t("target.ntfyServer")}>
                <Input
                  value={ntfyServer}
                  onChange={(e) => setNtfyServer(e.target.value)}
                  placeholder="https://ntfy.sh (默认公共服务器)"
                />
              </Field>
              <Field label={t("target.ntfyToken")}>
                <Input
                  type="password"
                  value={ntfyToken}
                  onChange={(e) => setNtfyToken(e.target.value)}
                  placeholder="tk_... (若为私有 Topic)"
                />
              </Field>
            </>
          )}

          {type === "webhook" && (
            <>
              <Field label={t("target.webhookUrl")}>
                <Input
                  value={webhookUrl}
                  onChange={(e) => setWebhookUrl(e.target.value)}
                  placeholder="https://open.feishu.cn/... 或 https://api.telegram.org/..."
                  required
                />
              </Field>
              <Field label={t("target.webhookHeaders")}>
                <Textarea
                  value={webhookHeaders}
                  onChange={(e) => setWebhookHeaders(e.target.value)}
                  placeholder='{"Authorization": "Bearer token", "X-Custom": "val"}'
                  rows={3}
                />
              </Field>
            </>
          )}
        </div>

        {/* Priority Multi-select */}
        <div>
          <Label>{t("target.priorities")}</Label>
          <div className="flex flex-wrap gap-2 pt-1">
            {ALL_PRIORITIES.map((p) => {
              const active = priorities.includes(p);
              return (
                <button
                  key={p}
                  type="button"
                  onClick={() => togglePriority(p)}
                  className={cn(
                    "flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors",
                    active
                      ? "border-brand bg-brand-soft text-brand-strong dark:bg-brand-soft-dark"
                      : "border-line bg-surface text-ink-tertiary hover:border-line-strong",
                  )}
                >
                  <PriorityDot priority={p} label={p} />
                  <span className="capitalize">{p}</span>
                  {active && <Check className="size-3" />}
                </button>
              );
            })}
          </div>
        </div>

        {/* Channel Filter Multi-select */}
        <div>
          <div className="flex items-center justify-between pb-1.5">
            <Label className="mb-0">{t("target.channels")}</Label>
            <label className="flex cursor-pointer items-center gap-1.5 text-xs text-ink-secondary">
              <input
                type="checkbox"
                checked={allChannels}
                onChange={(e) => setAllChannels(e.target.checked)}
                className="size-3.5 rounded border-line-strong text-brand"
              />
              {t("target.allChannels")}
            </label>
          </div>

          {!allChannels && (
            <div className="flex flex-wrap gap-1.5 pt-1">
              {channels.map((ch) => {
                const active = selectedChannels.includes(ch.slug);
                return (
                  <button
                    key={ch.slug}
                    type="button"
                    onClick={() => toggleChannel(ch.slug)}
                    className={cn(
                      "rounded-md border px-2 py-1 text-xs transition-colors",
                      active
                        ? "border-brand bg-brand-soft text-brand-strong font-medium"
                        : "border-line bg-surface text-ink-secondary hover:border-line-strong",
                    )}
                  >
                    {ch.name} ({ch.slug})
                  </button>
                );
              })}
            </div>
          )}
        </div>

        <div className="flex justify-end gap-2 pt-3 border-t border-line">
          <Button variant="secondary" type="button" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            variant="primary"
            type="submit"
            disabled={createTarget.isPending || updateTarget.isPending}
          >
            {t("common.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
