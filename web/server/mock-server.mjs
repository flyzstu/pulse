/**
 * Pulse contract mock server — LOCAL DEVELOPMENT / VERIFICATION ONLY.
 *
 * Implements docs/contracts/pulse-contract-v1 in-memory:
 *  - REST per openapi.yaml (session cookie auth, cursor pagination,
 *    status transitions, one-time API keys, idempotent nothing (no ingest UI)).
 *  - WebSocket per websocket-v1.schema.json: ticket auth, server.connected,
 *    client.subscribe/ping/resume, replay + resumed, live events,
 *    global sequence with legal gaps, resync_required never fired (memory keeps all).
 *
 * Run: npm run dev:mock   (listens on :8080)
 * Dev frontend proxy: PULSE_API_PROXY=http://localhost:8080 npm run dev
 */
import http from "node:http";
import crypto from "node:crypto";
import { WebSocketServer } from "ws";

const PORT = Number(process.env.MOCK_PORT ?? 8080);
const SESSION_COOKIE = "pulse_session=mock-session-1; Path=/; HttpOnly; Secure; SameSite=Strict";
// v1.2 double-submit CSRF: non-HttpOnly so client JS can echo it in X-CSRF-Token.
const CSRF_VALUE = "mock-csrf-token";
const CSRF_COOKIE = `pulse_csrf=${CSRF_VALUE}; Path=/; Secure; SameSite=Strict`;

const uuid = () => crypto.randomUUID();
const now = () => new Date().toISOString();

/* ------------------------------ in-memory state ----------------------------- */

const channels = [
  { id: uuid(), slug: "alerts", name: "Alerts", description: "Urgent operational alerts", push_enabled: true, push_scope: "all", push_device_ids: [], created_at: now() },
  { id: uuid(), slug: "builds", name: "Builds", description: "CI/CD pipeline results", push_enabled: true, push_scope: "all", push_device_ids: [], created_at: now() },
  { id: uuid(), slug: "agents", name: "Agents", description: "Autonomous agent reports", push_enabled: true, push_scope: "selected", push_device_ids: [], created_at: now() },
  { id: uuid(), slug: "general", name: "General", description: "Everything else", push_enabled: false, push_scope: "all", push_device_ids: [], created_at: now() },
];

const channelTokens = new Map();
const channelDestinations = new Map();
for (const channel of channels) {
  channelTokens.set(channel.id, [
    {
      id: uuid(),
      channel_id: channel.id,
      label: `${channel.slug} sender`,
      key: `pch_mock_${channel.slug}`,
      key_prefix: "pch_mock",
      created_at: now(),
      last_used_at: null,
      revoked_at: null,
    },
  ]);
  channelDestinations.set(channel.id, []);
}

const devices = [];

function channelView(channel) {
  return {
    ...channel,
    token_count: (channelTokens.get(channel.id) ?? []).filter((t) => !t.revoked_at).length,
    destination_count: (channelDestinations.get(channel.id) ?? []).length,
    push_device_ids: channel.push_device_ids ?? [],
  };
}

function tokenView(token) {
  const { key, ...rest } = token;
  return rest;
}

function redactDestination(destination) {
  const config = { ...(destination.config ?? {}) };
  if (destination.type === "bark" && config.device_key) config.device_key = "***";
  if (destination.type === "ntfy" && config.token) config.token = "***";
  if (destination.type === "webhook") {
    if (config.url) config.url = "***";
    if (config.headers) config.headers = Object.fromEntries(Object.keys(config.headers).map((key) => [key, "***"]));
  }
  return { ...destination, config };
}

let sequence = 0;
/** @type {Array<import('./types').EventEnvelope & {data: any}>} */
const events = [];

const messages = [];
function seedMessage(partial) {
  const channel = channels.find((c) => c.slug === partial.channel) ?? channels[0];
  const token = (channelTokens.get(channel.id) ?? [])[0];
  const msg = {
    id: uuid(),
    title: partial.title,
    body: partial.body ?? null,
    source: { id: token?.id ?? channel.id, name: partial.sourceName ?? token?.label ?? "Mock sender" },
    channel: partial.channel,
    priority: partial.priority ?? "normal",
    status: partial.status ?? "unread",
    starred: partial.starred ?? false,
    dedup_key: null,
    payload: partial.payload,
    created_at: new Date(Date.now() - (partial.minsAgo ?? 30) * 60_000).toISOString(),
    read_at: null,
    archived_at: null,
  };
  applyStatus(msg, msg.status);
  messages.push(msg);
  return msg;
}

function applyStatus(msg, status) {
  msg.status = status;
  if (status === "read") msg.read_at = msg.read_at ?? now();
  if (status === "unread") msg.read_at = null;
  if (status === "archived") msg.archived_at = msg.archived_at ?? now();
  else if (status !== "archived") msg.archived_at = null;
}

const demos = [
  { title: "Pod payments-api-7d9f is CrashLoopBackOff", body: "Container `payments-api` in namespace `prod` has restarted **14 times** in 10 minutes.\n\nExit code `1` — likely a failed config mount.", sourceName: "Kubernetes Prod", channel: "alerts", priority: "critical", starred: true, minsAgo: 4, payload: { restartCount: 14, exitCode: 1 } },
  { title: "Redis memory usage above 88% on cache-01", body: "Used memory **11.2 GB** of 12.8 GB. Evicted keys in the last hour: 42,318.", sourceName: "HTTP Ingest", channel: "alerts", priority: "high", minsAgo: 26, payload: { used: "11.19G", max: "12.80G" } },
  { title: "Build failed — web-ui / deploy-preview (#1284)", body: "Job `typecheck` failed on commit `a3f19c2`.", sourceName: "GitHub Actions", channel: "builds", priority: "high", minsAgo: 52, payload: { run: 1284, conclusion: "failure" } },
  { title: "中文测试：数据库主库磁盘使用率已达 91%", body: "磁盘剩余空间不足 **9%**，预计 6 小时后写满。建议清理慢查询日志。", sourceName: "Ops Agent", channel: "alerts", priority: "high", minsAgo: 8, payload: { 使用率: "91%", 剩余: "83 GB" } },
  { title: "Agent task finished: weekly dependency audit", body: "Scanned **37 repos** in 6m 12s. 3 critical CVEs found.", sourceName: "Ops Agent", channel: "agents", priority: "normal", starred: true, status: "read", minsAgo: 95 },
  { title: "Nightly backup completed — 214 GB", body: "Full snapshot verified with checksum, uploaded off-site.", sourceName: "Ops Agent", channel: "general", priority: "low", status: "read", minsAgo: 184, payload: { sizeGb: 214, minutes: 42 } },
  { title: "Rollout complete — pulse/api to 1.8.0", body: "All **6 replicas** healthy. P95 latency steady at 41ms.", sourceName: "Kubernetes Prod", channel: "builds", priority: "normal", status: "read", minsAgo: 322 },
  { title: "SSL certificate expires in 12 days — app.example.com", body: "Auto-renew failed twice: DNS-01 challenge timeout.", sourceName: "HTTP Ingest", channel: "alerts", priority: "high", minsAgo: 520, payload: { domain: "app.example.com", daysRemaining: 12 } },
  { title: "Image pushed — registry.local/pulse/api:1.8.0", body: "Multi-arch build succeeded, size down 18%.", sourceName: "GitHub Actions", channel: "builds", priority: "normal", status: "read", minsAgo: 320 },
  { title: "HPA scaled web tier 4 → 8", body: "CPU above 70% for five minutes; scaled and recovered.", sourceName: "Kubernetes Prod", channel: "system", priority: "low", status: "read", minsAgo: 4300 },
  { title: "Heartbeat: stripe-forwarder alive", body: "1,203 events processed in the last hour. Lag: 0.", sourceName: "HTTP Ingest", channel: "general", priority: "low", status: "read", minsAgo: 1560 },
  { title: "Agent cleaned 64 GB of build artifacts", body: "Removed artifacts older than 14 days.", sourceName: "Ops Agent", channel: "agents", priority: "low", status: "read", minsAgo: 6000 },
];
demos.forEach(seedMessage);
// Extra filler for pagination testing (30+ total).
for (let i = 0; i < 26; i++) {
  seedMessage({
    title: `Historic sync event #${i + 1}`,
    body: `Archived sync log entry ${i + 1}.`,
    sourceName: "HTTP Ingest",
    channel: i % 2 ? "builds" : "general",
    priority: i % 4 === 0 ? "low" : "normal",
    status: "read",
    minsAgo: 7000 + i * 137,
  });
}

const settings = {
  theme: "system",
  default_channel: "alerts",
  quiet_hours: null,
};

/* --------------------------------- events ----------------------------------- */

function recordEvent(type, aggregateType, aggregateId, data) {
  // Gaps are legal per contract; inject one every so often.
  sequence += crypto.randomInt(0, 10) === 0 ? 2 : 1;
  const envelope = {
    id: uuid(),
    type,
    version: 1,
    occurred_at: now(),
    sequence,
    aggregate: { type: aggregateType, id: aggregateId },
    data,
  };
  events.push(envelope);
  broadcast(envelope);
}

/* ---------------------------------- http ------------------------------------ */

function json(res, status, payload, extraHeaders = {}) {
  const body = payload === undefined ? "" : JSON.stringify(payload);
  res.writeHead(status, {
    "Content-Type": "application/json",
    "Access-Control-Allow-Origin": "http://localhost:5173",
    "Access-Control-Allow-Credentials": "true",
    "Access-Control-Allow-Headers": "Content-Type, X-Request-ID, X-CSRF-Token, Idempotency-Key, Authorization",
    "Access-Control-Allow-Methods": "GET, POST, PATCH, DELETE, OPTIONS",
    ...extraHeaders,
  });
  res.end(body);
}

function errorEnvelope(res, status, code, message) {
  json(res, status, { error: { code, message, request_id: uuid() } });
}

function hasSession(req) {
  return (req.headers.cookie ?? "").includes("pulse_session=mock-session-1");
}

/** Contract ordering: created_at DESC, id DESC. */
function sortMessages(list) {
  return [...list].sort((a, b) =>
    a.created_at === b.created_at
      ? (a.id < b.id ? 1 : -1)
      : (a.created_at < b.created_at ? 1 : -1),
  );
}

function filterMessages(query) {
  let list = messages.filter((m) => m.status !== "deleted");
  if (query.status) list = list.filter((m) => m.status === query.status);
  if (query.priority) list = list.filter((m) => m.priority === query.priority);
  if (query.channel) list = list.filter((m) => m.channel === query.channel);
  if (query.starred === "true") list = list.filter((m) => m.starred);
  if (query.starred === "false") list = list.filter((m) => !m.starred);
  if (query.q) {
    const q = String(query.q).toLowerCase();
    list = list.filter((m) => m.title.toLowerCase().includes(q) || (m.body ?? "").toLowerCase().includes(q));
  }
  return sortMessages(list);
}

/** Opaque-ish cursor: base64(sortKey) bound to the filter fingerprint. */
function makeCursor(msg, fingerprint) {
  return Buffer.from(JSON.stringify([msg.created_at, msg.id, fingerprint])).toString("base64url");
}

function fingerprintOf(query) {
  return JSON.stringify([query.status, query.priority, query.channel, query.starred, query.q]);
}

const server = http.createServer((req, res) => {
  const url = new URL(req.url ?? "/", `http://localhost:${PORT}`);
  const path = url.pathname;
  const query = Object.fromEntries(url.searchParams);

  if (req.method === "OPTIONS") {
    json(res, 204, undefined);
    return;
  }

  /* health */
  if (path === "/healthz") return json(res, 200, { status: "ok", version: "mock-1.0.0" });

  /* ---- mock-only test hook (not part of the contract) ---- */
  if (path === "/__mock/inject" && req.method === "POST") {
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      const input = JSON.parse(body || "{}");
      const msg = seedMessage({
        title: input.title ?? "Injected test message",
        body: input.body ?? "Injected via the mock server to exercise realtime updates.",
        sourceName: input.sourceName ?? "HTTP Ingest",
        channel: input.channel ?? "alerts",
        priority: input.priority ?? "normal",
        minsAgo: 0,
      });
      recordEvent("message.created", "message", msg.id, {
        title: msg.title, status: msg.status, priority: msg.priority,
      });
      json(res, 201, { data: msg });
    });
    return;
  }
  if (path === "/readyz") return json(res, 200, { status: "ok" });

  /* everything below needs a dashboard session */
  if (path.startsWith("/api/")) {
    const mutating = !["GET", "HEAD", "OPTIONS"].includes(req.method ?? "GET");
    // v1.2 double-submit CSRF: header must equal the pulse_csrf cookie.
    if (mutating) {
      const cookies = Object.fromEntries(
        (req.headers.cookie ?? "")
          .split("; ")
          .filter(Boolean)
          .map((c) => [c.slice(0, c.indexOf("=")), decodeURIComponent(c.slice(c.indexOf("=") + 1))]),
      );
      if (!cookies.pulse_csrf || req.headers["x-csrf-token"] !== cookies.pulse_csrf) {
        return errorEnvelope(res, 400, "csrf_failed", "Missing or mismatching X-CSRF-Token");
      }
    }
    const authed = hasSession(req);

    if (path === "/api/v1/session") {
      if (req.method === "GET") {
        if (!authed) return errorEnvelope(res, 401, "unauthorized", "No active session");
        return json(res, 200, { data: { authenticated: true, mode: "single" } }, { "Set-Cookie": CSRF_COOKIE });
      }
      if (req.method === "DELETE") {
        if (!authed) return errorEnvelope(res, 401, "unauthorized", "No active session");
        res.setHeader("Set-Cookie", [
          "pulse_session=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Strict",
          "pulse_csrf=; Path=/; Max-Age=0; Secure; SameSite=Strict",
        ]);
        return json(res, 204, undefined);
      }
    }

    if (!authed) return errorEnvelope(res, 401, "unauthorized", "No active session");

    if (path === "/api/v1/stats" && req.method === "GET") {
      const unread = messages.filter((m) => m.status === "unread").length;
      return json(res, 200, {
        data: {
          unread,
          total: messages.length,
          archived: messages.filter((m) => m.status === "archived").length,
          critical_unread: messages.filter((m) => m.status === "unread" && m.priority === "critical").length,
        },
      });
    }

    if (path === "/api/v1/messages") {
      if (req.method === "GET") {
        const fingerprint = fingerprintOf(query);
        let list = filterMessages(query);
        const cursor = query.cursor;
        if (cursor) {
          try {
            const [afterCreated, afterId, cursorFingerprint] = JSON.parse(Buffer.from(cursor, "base64url").toString());
            if (cursorFingerprint !== fingerprint) {
              return errorEnvelope(res, 400, "cursor_mismatch", "Cursor does not match current filters");
            }
            list = list.filter(
              (m) => m.created_at < afterCreated || (m.created_at === afterCreated && m.id < afterId),
            );
          } catch {
            return errorEnvelope(res, 400, "invalid_cursor", "Malformed cursor");
          }
        }
        const limit = Math.min(100, Math.max(1, Number(query.limit ?? 30)));
        const page = list.slice(0, limit);
        const hasMore = list.length > limit;
        const last = page.at(-1);
        return json(res, 200, {
          data: page,
          meta: { has_more: hasMore, next_cursor: hasMore && last ? makeCursor(last, fingerprint) : null },
        });
      }
      // POST /messages is SourceApiKey-only; the dashboard session must not create.
      return errorEnvelope(res, 401, "source_key_required", "Message creation requires a source API key");
    }

    let match = path.match(/^\/api\/v1\/messages\/([^/]+)$/);
    if (match) {
      const msg = messages.find((m) => m.id === match[1] && m.status !== "deleted");
      if (!msg) return errorEnvelope(res, 404, "not_found", "Message not found");
      if (req.method === "GET") return json(res, 200, { data: msg });
      if (req.method === "PATCH") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          if (input.status && !isValidTransition(msg.status, input.status)) {
            return errorEnvelope(res, 409, "invalid_transition", `Cannot transition ${msg.status} -> ${input.status}`);
          }
          if (input.status) applyStatus(msg, input.status);
          if (typeof input.starred === "boolean") msg.starred = input.starred;
          recordEvent(
            input.status === "read" ? "message.read"
            : input.status === "unread" ? "message.unread"
            : input.status === "archived" ? "message.archived"
            : input.status === "unread" ? "message.restored"
            : input.starred !== undefined ? "message.starred"
            : "message.updated",
            "message", msg.id,
            { status: msg.status, starred: msg.starred, title: msg.title },
          );
          json(res, 200, { data: msg });
        });
        return;
      }
      if (req.method === "DELETE") {
        msg.status = "deleted";
        recordEvent("message.deleted", "message", msg.id, {});
        return json(res, 204, undefined);
      }
    }

    if (path === "/api/v1/channels") {
      if (req.method === "GET") return json(res, 200, { data: channels.map(channelView) });
      if (req.method === "POST") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          const slugOk = /^[a-z0-9][a-z0-9_-]{0,63}$/.test(input.slug ?? "");
          if (!input.name || !slugOk) return errorEnvelope(res, 422, "validation_failed", "Valid slug and name required");
          if (channels.some((c) => c.slug === input.slug)) {
            return errorEnvelope(res, 409, "conflict", "A channel with this slug already exists");
          }
          const channel = {
            id: uuid(),
            slug: input.slug,
            name: input.name,
            description: input.description ?? null,
            push_enabled: input.push_enabled ?? true,
            push_scope: input.push_scope ?? "all",
            push_device_ids: Array.isArray(input.push_device_ids) ? input.push_device_ids : [],
            created_at: now(),
          };
          channels.push(channel);
          channelTokens.set(channel.id, []);
          channelDestinations.set(channel.id, []);
          let token;
          if (input.issue_token) {
            token = {
              id: uuid(),
              channel_id: channel.id,
              label: input.issue_token.label || `${channel.name} sender`,
              key: `pch_mock_${crypto.randomBytes(12).toString("hex")}`,
              key_prefix: "pch_mock",
              created_at: now(),
              last_used_at: null,
              revoked_at: null,
            };
            channelTokens.get(channel.id).push(token);
          }
          for (const destination of Array.isArray(input.destinations) ? input.destinations : []) {
            channelDestinations.get(channel.id).push({
              id: uuid(),
              channel_id: channel.id,
              name: destination.name || destination.type,
              type: destination.type,
              enabled: destination.enabled ?? true,
              config: destination.config ?? {},
              min_priority: destination.min_priority ?? "low",
              created_at: now(),
              updated_at: now(),
            });
          }
          const data = { channel: channelView(channel), destinations: channelDestinations.get(channel.id).map(redactDestination) };
          if (token) data.token = token;
          json(res, 201, { data });
        });
        return;
      }
    }

    match = path.match(/^\/api\/v1\/channels\/([^/]+)$/);
    if (match) {
      const channel = channels.find((c) => c.id === match[1]);
      if (!channel) return errorEnvelope(res, 404, "not_found", "Channel not found");
      if (req.method === "GET") {
        return json(res, 200, { data: { channel: channelView(channel), destinations: (channelDestinations.get(channel.id) ?? []).map(redactDestination) } });
      }
      if (req.method === "PATCH") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          if (typeof input.name === "string") channel.name = input.name;
          if (typeof input.description === "string") channel.description = input.description;
          if (typeof input.push_enabled === "boolean") channel.push_enabled = input.push_enabled;
          if (input.push_scope === "all" || input.push_scope === "selected") channel.push_scope = input.push_scope;
          if (channel.push_scope === "all") channel.push_device_ids = [];
          else if (Array.isArray(input.push_device_ids)) channel.push_device_ids = input.push_device_ids;
          json(res, 200, { data: { channel: channelView(channel), destinations: (channelDestinations.get(channel.id) ?? []).map(redactDestination) } });
        });
        return;
      }
      if (req.method === "DELETE") {
        const inUse = messages.some((m) => m.channel === channel.slug && m.status !== "deleted");
        if (inUse) return errorEnvelope(res, 409, "channel_in_use", "Channel is referenced by messages");
        channels.splice(channels.indexOf(channel), 1);
        channelTokens.delete(channel.id);
        channelDestinations.delete(channel.id);
        return json(res, 204, undefined);
      }
    }

    match = path.match(/^\/api\/v1\/channels\/([^/]+)\/tokens$/);
    if (match) {
      const channel = channels.find((c) => c.id === match[1]);
      if (!channel) return errorEnvelope(res, 404, "not_found", "Channel not found");
      const tokens = channelTokens.get(channel.id) ?? [];
      if (req.method === "GET") return json(res, 200, { data: tokens.map(tokenView) });
      if (req.method === "POST") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          const token = {
            id: uuid(),
            channel_id: channel.id,
            label: input.label || `${channel.name} sender`,
            key: `pch_mock_${crypto.randomBytes(12).toString("hex")}`,
            key_prefix: "pch_mock",
            created_at: now(),
            last_used_at: null,
            revoked_at: null,
          };
          tokens.push(token);
          json(res, 201, { data: token });
        });
        return;
      }
    }

    match = path.match(/^\/api\/v1\/channels\/([^/]+)\/tokens\/([^/]+)$/);
    if (match && req.method === "DELETE") {
      const tokens = channelTokens.get(match[1]) ?? [];
      const token = tokens.find((t) => t.id === match[2]);
      if (!token) return errorEnvelope(res, 404, "not_found", "Channel token not found");
      token.revoked_at = now();
      return json(res, 204, undefined);
    }

    match = path.match(/^\/api\/v1\/channels\/([^/]+)\/tokens\/([^/]+)\/rotate$/);
    if (match && req.method === "POST") {
      const channel = channels.find((c) => c.id === match[1]);
      const tokens = channelTokens.get(match[1]) ?? [];
      const token = tokens.find((t) => t.id === match[2] && !t.revoked_at);
      if (!channel || !token) return errorEnvelope(res, 404, "not_found", "Channel token not found");
      token.revoked_at = now();
      const created = {
        id: uuid(),
        channel_id: channel.id,
        label: token.label,
        key: `pch_mock_${crypto.randomBytes(12).toString("hex")}`,
        key_prefix: "pch_mock",
        created_at: now(),
        last_used_at: null,
        revoked_at: null,
      };
      tokens.push(created);
      return json(res, 200, { data: created });
    }

    match = path.match(/^\/api\/v1\/channels\/([^/]+)\/destinations$/);
    if (match) {
      const channel = channels.find((c) => c.id === match[1]);
      if (!channel) return errorEnvelope(res, 404, "not_found", "Channel not found");
      const destinations = channelDestinations.get(channel.id) ?? [];
      if (req.method === "GET") return json(res, 200, { data: destinations.map(redactDestination) });
      if (req.method === "POST") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          if (!["bark", "ntfy", "webhook"].includes(input.type)) {
            return errorEnvelope(res, 422, "validation_failed", "Invalid destination type");
          }
          const destination = {
            id: uuid(),
            channel_id: channel.id,
            name: input.name || input.type,
            type: input.type,
            enabled: input.enabled ?? true,
            config: input.config ?? {},
            min_priority: input.min_priority ?? "low",
            created_at: now(),
            updated_at: now(),
          };
          destinations.push(destination);
          json(res, 201, { data: redactDestination(destination) });
        });
        return;
      }
    }

    match = path.match(/^\/api\/v1\/channels\/([^/]+)\/destinations\/([^/]+)$/);
    if (match) {
      const destinations = channelDestinations.get(match[1]) ?? [];
      const destination = destinations.find((d) => d.id === match[2]);
      if (!destination) return errorEnvelope(res, 404, "not_found", "Destination not found");
      if (req.method === "PATCH") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          if (typeof input.name === "string") destination.name = input.name;
          if (["bark", "ntfy", "webhook"].includes(input.type)) destination.type = input.type;
          if (typeof input.enabled === "boolean") destination.enabled = input.enabled;
          if (input.min_priority) destination.min_priority = input.min_priority;
          if (input.config && typeof input.config === "object") {
            const config = { ...destination.config };
            for (const [key, value] of Object.entries(input.config)) {
              if (value === "***") continue;
              if (value === null) delete config[key];
              else config[key] = value;
            }
            destination.config = config;
          }
          destination.updated_at = now();
          json(res, 200, { data: redactDestination(destination) });
        });
        return;
      }
      if (req.method === "DELETE") {
        destinations.splice(destinations.indexOf(destination), 1);
        return json(res, 204, undefined);
      }
    }

    match = path.match(/^\/api\/v1\/channels\/([^/]+)\/destinations\/([^/]+)\/test$/);
    if (match && req.method === "POST") {
      const destinations = channelDestinations.get(match[1]) ?? [];
      const destination = destinations.find((d) => d.id === match[2]);
      if (!destination) return errorEnvelope(res, 404, "not_found", "Destination not found");
      return json(res, 200, { data: { success: true, message: "Test notification delivered successfully" } });
    }

    if (path === "/api/v1/devices") return json(res, 200, { data: devices });
    if (path === "/api/v1/devices/register" && req.method === "POST") {
      let body = "";
      req.on("data", (c) => (body += c));
      req.on("end", () => {
        const input = JSON.parse(body || "{}");
        if (!input.installation_id || !input.name || !input.platform) {
          return errorEnvelope(res, 422, "validation_failed", "installation_id, name and platform are required");
        }
        let device = devices.find((d) => d.installation_id === input.installation_id);
        if (device) {
          device.platform = input.platform;
          device.user_agent = input.user_agent ?? device.user_agent;
          device.last_seen_at = now();
          recordEvent("device.updated", "device", device.id, { name: device.name });
          return json(res, 200, { data: device });
        }
        device = {
          id: uuid(),
          installation_id: input.installation_id,
          name: input.name,
          identifier: input.identifier ?? `mock-${crypto.randomBytes(4).toString("hex")}`,
          platform: input.platform,
          user_agent: input.user_agent ?? null,
          enabled: true,
          min_priority: "low",
          last_seen_at: now(),
          created_at: now(),
        };
        devices.push(device);
        json(res, 201, { data: device });
      });
      return;
    }

    match = path.match(/^\/api\/v1\/devices\/([^/]+)$/);
    if (match) {
      const device = devices.find((d) => d.id === match[1]);
      if (!device) return errorEnvelope(res, 404, "not_found", "Device not found");
      if (req.method === "PATCH") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          if (typeof input.name === "string") device.name = input.name;
          if (typeof input.identifier === "string") device.identifier = input.identifier;
          if (typeof input.min_priority === "string") device.min_priority = input.min_priority;
          recordEvent("device.updated", "device", device.id, { name: device.name });
          json(res, 200, { data: device });
        });
        return;
      }
      if (req.method === "DELETE") {
        devices.splice(devices.indexOf(device), 1);
        return json(res, 204, undefined);
      }
    }

    if (path === "/api/v1/push/vapid-public-key") {
      // Real deployments return their production key; mock echoes a placeholder.
      return json(res, 200, { data: { public_key: "BMockVapidPublicKeyNotUsableForRealPush_0000000000000000000000000000000000000000" } });
    }
    if (path === "/api/v1/push/subscriptions") {
      if (req.method === "GET") return json(res, 200, { data: pushSubscriptions });
      if (req.method === "POST") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          if (!input.device_id || !input.subscription?.endpoint || !input.subscription?.keys) {
            return errorEnvelope(res, 422, "validation_failed", "device_id, subscription.endpoint and keys required");
          }
          let sub = pushSubscriptions.find((s) => s.endpoint === input.subscription.endpoint);
          if (sub) {
            sub.device_id = input.device_id;
            return json(res, 200, { data: sub });
          }
          sub = {
            id: uuid(),
            device_id: input.device_id,
            endpoint: input.subscription.endpoint,
            expiration_time: input.subscription.expirationTime ?? null,
            created_at: now(),
          };
          pushSubscriptions.push(sub);
          json(res, 201, { data: sub });
        });
        return;
      }
    }
    match = path.match(/^\/api\/v1\/push\/subscriptions\/([^/]+)$/);
    if (match && req.method === "DELETE") {
      const idx = pushSubscriptions.findIndex((s) => s.id === match[1]);
      if (idx !== -1) pushSubscriptions.splice(idx, 1);
      return json(res, 204, undefined);
    }

    if (path === "/api/v1/events" && req.method === "GET") {
      const after = Number(query.after_sequence ?? 0);
      if (after < events[0]?.sequence - 500) {
        return errorEnvelope(res, 410, "cursor_expired", "Requested history has expired");
      }
      const through = query.through_sequence ? Number(query.through_sequence) : undefined;
      const limit = Math.min(500, Number(query.limit ?? 200));
      const list = events.filter((e) => e.sequence > after && (through === undefined || e.sequence <= through));
      const page = list.slice(0, limit);
      const last = page.at(-1);
      const hasMore = list.length > limit;
      return json(res, 200, {
        data: page,
        meta: {
          has_more: hasMore,
          next_cursor: hasMore && last ? String(last.sequence) : null,
          latest_sequence: sequence,
          through_sequence: through ?? last?.sequence ?? after,
        },
      });
    }

    if (path === "/api/v1/ws-ticket" && req.method === "POST") {
      const ticket = crypto.randomBytes(24).toString("base64url");
      wsTickets.set(ticket, Date.now() + 30_000);
      return json(res, 201, { data: { ticket, expires_at: new Date(Date.now() + 30_000).toISOString() } });
    }

    if (path === "/api/v1/settings") {
      if (req.method === "GET") return json(res, 200, { data: settings });
      if (req.method === "PATCH") {
        let body = "";
        req.on("data", (c) => (body += c));
        req.on("end", () => {
          const input = JSON.parse(body || "{}");
          if (input.theme) settings.theme = input.theme;
          if (typeof input.default_channel === "string") settings.default_channel = input.default_channel;
          if (input.quiet_hours !== undefined) settings.quiet_hours = input.quiet_hours;
          json(res, 200, { data: settings });
        });
        return;
      }
    }

    return errorEnvelope(res, 404, "not_found", `No route: ${req.method} ${path}`);
  }

  return errorEnvelope(res, 404, "not_found", "Not found");
});

function isValidTransition(from, to) {
  if (from === to) return true;
  if (from === "archived") return to === "unread" || to === "read";
  if (to === "archived") return true;
  return (from === "unread" && to === "read") || (from === "read" && to === "unread");
}

const pushSubscriptions = [];
const wsTickets = new Map();

/* ------------------------------ websocket side ------------------------------ */

const wss = new WebSocketServer({ noServer: true });
/** @type {Set<import('ws').WebSocket>} */
const liveClients = new Set();

server.on("upgrade", (req, socket, head) => {
  const url = new URL(req.url ?? "/", `http://localhost:${PORT}`);
  if (url.pathname !== "/api/v1/ws") {
    socket.destroy();
    return;
  }
  const ticket = url.searchParams.get("ticket") ?? "";
  const issuedAt = wsTickets.get(ticket);
  wsTickets.delete(ticket);
  if (!issuedAt || issuedAt < Date.now()) {
    socket.write("HTTP/1.1 401 Unauthorized\r\n\r\n");
    socket.destroy();
    return;
  }
  wss.handleUpgrade(req, socket, head, (ws) => {
    wss.emit("connection", ws, req);
  });
});

wss.on("connection", (ws) => {
  liveClients.add(ws);
  let subscribed = false;
  const pingTimer = setInterval(() => {
    // Server heartbeats its own ping frame per contract? The contract defines
    // client.ping; the server relies on receiving them. Enforce staleness:
    if (Date.now() - lastClientPing > 90_000) {
      ws.terminate();
    }
  }, 30_000);
  let lastClientPing = Date.now();

  ws.send(JSON.stringify({
    type: "server.connected",
    data: {
      connection_id: uuid(),
      heartbeat_interval_seconds: 30,
      server_time: now(),
      latest_sequence: sequence,
    },
  }));

  ws.on("message", (raw) => {
    let frame;
    try {
      frame = JSON.parse(String(raw));
    } catch {
      return;
    }
    lastClientPing = Date.now();

    switch (frame.type) {
      case "client.ping": {
        ws.send(JSON.stringify({ type: "server.pong", request_id: frame.request_id, data: { server_time: now() } }));
        break;
      }
      case "client.subscribe": {
        subscribed = true;
        ws.send(JSON.stringify({
          type: "server.subscribed",
          request_id: frame.request_id,
          data: { channels: frame.data?.channels ?? [] },
        }));
        break;
      }
      case "client.resume": {
        const after = Number(frame.data?.after_sequence ?? 0);
        if (after > sequence) {
          ws.send(JSON.stringify({
            type: "server.error",
            data: { code: "unknown_sequence", message: "Client is ahead of the server", retryable: false },
          }));
          break;
        }
        // Race-free handoff: capture H, replay (after, H], then go live.
        const H = sequence;
        const replay = events.filter((e) => e.sequence > after && e.sequence <= H);
        for (const envelope of replay) {
          ws.send(JSON.stringify(envelope));
        }
        ws.send(JSON.stringify({
          type: "server.resumed",
          request_id: frame.request_id,
          data: { after_sequence: after, through_sequence: H, latest_sequence: sequence, has_more: false },
        }));
        // Live events flow automatically from recordEvent → broadcast.
        void subscribed;
        break;
      }
      default:
        break;
    }
  });

  ws.on("close", () => {
    liveClients.delete(ws);
    clearInterval(pingTimer);
  });
});

function broadcast(envelope) {
  const payload = JSON.stringify(envelope);
  for (const client of liveClients) {
    if (client.readyState === 1) client.send(payload);
  }
}

server.listen(PORT, () => {
  console.log(`Pulse contract mock server listening on http://localhost:${PORT}`);
  console.log(`WebSocket endpoint: ws://localhost:${PORT}/api/v1/ws?ticket=...`);
  console.log(`Seed: ${messages.length} messages, ${channels.length} channels`);
});
