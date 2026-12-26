import { create } from "zustand";
import type {
  WsClientFrame,
  WsServerFrame,
  WsServerEvent,
} from "@/api/types";
import { createWebSocketTicket, replayEvents } from "@/api/events";
import { buildWebSocketUrl } from "@/api/ws";
import type { ConnectionStatus } from "@/types";

const SEQUENCE_KEY = "pulse.last_sequence";
const MAX_BACKOFF_MS = 30_000;
const BASE_BACKOFF_MS = 1_000;

/** Local last-successfully-applied global sequence (persisted). */
export function lastAppliedSequence(): number {
  const raw = Number(localStorage.getItem(SEQUENCE_KEY) ?? "0");
  return Number.isFinite(raw) && raw > 0 ? raw : 0;
}

/** Persist only after events have been applied, throttled. */
let persistTimer: number | null = null;
function persistSequence() {
  if (persistTimer !== null) return;
  persistTimer = window.setTimeout(() => {
    persistTimer = null;
    localStorage.setItem(SEQUENCE_KEY, String(useRealtime.getState().appliedSequence));
  }, 300);
}

interface RealtimeState {
  status: ConnectionStatus;
  /** Last successfully applied global sequence (advanced only after apply). */
  appliedSequence: number;
  subscribedChannels: string[];
  start: (channels: string[]) => void;
  stop: () => void;
  resync: () => void;
  /** Clears sequence + seen-event state and closes the socket (logout). */
  reset: () => void;
}

export const useRealtime = create<RealtimeState>()((set) => ({
  status: "disconnected",
  appliedSequence: lastAppliedSequence(),
  subscribedChannels: [],

  start: (channels) => {
    set({ subscribedChannels: channels });
    engine.channels = channels;
    engine.start();
  },

  stop: () => {
    engine.stop();
    set({ status: "disconnected" });
  },

  resync: () => {
    engine.requestResync();
  },

  reset: () => {
    engine.reset();
  },
}));

/**
 * Event sink wired by the app: given an event, apply it to client caches
 * (idempotently) and resolve when applied. Sequence advances only on resolve.
 */
type EventHandler = (event: WsServerEvent) => Promise<void> | void;
let eventHandler: EventHandler = () => {};
export function setRealtimeEventHandler(handler: EventHandler) {
  eventHandler = handler;
}

type ResyncHandler = () => void | Promise<void>;
let resyncHandler: ResyncHandler = () => {};
export function setRealtimeResyncHandler(handler: ResyncHandler) {
  resyncHandler = handler;
}

/**
 * Contract-compliant realtime client.
 *
 * Flow (per websocket-v1.schema.json + contract README):
 *   ticket → connect → server.connected → client.resume {after_sequence}
 *   → replayed events → server.resumed → live events.
 *   Gaps in sequence are legal and must never be treated as loss.
 *   Duplicate events are idempotent (skipped by event id, guarded by sequence).
 */
class RealtimeEngine {
  channels: string[] = [];
  private socket: WebSocket | null = null;
  private closedByUser = false;
  private attempt = 0;
  private reconnectTimer: number | null = null;
  private pingTimer: number | null = null;
  private pongTimer: number | null = null;
  private seenEventIds = new Set<string>();
  private resyncPending = false;
  /** Ticket fetch / socket creation in flight — dedupes wake-up reconnects. */
  private connecting = false;
  private lifecycleBound = false;
  /** Invalidates in-flight connect attempts (watchdog / stop races). */
  private connectGeneration = 0;

  start() {
    this.closedByUser = false;
    this.bindLifecycle();
    this.connect();
  }

  /**
   * Mobile browsers drop the socket when the app backgrounds; on resume the
   * backoff timer (up to 30s) would stall the first sync. Foreground and
   * network-regain events reconnect immediately.
   */
  private bindLifecycle() {
    if (this.lifecycleBound) return;
    this.lifecycleBound = true;
    window.addEventListener("online", this.wakeReconnect);
    document.addEventListener("visibilitychange", this.wakeReconnect);
  }

  private wakeReconnect = () => {
    if (this.closedByUser || document.visibilityState === "hidden") return;
    const alive = this.socket !== null && this.socket.readyState <= WebSocket.OPEN;
    if (alive || this.connecting) return;
    if (this.reconnectTimer !== null) {
      window.clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.attempt = 0;
    this.connect();
  };

  stop() {
    this.closedByUser = true;
    this.cleanup();
  }

  /**
   * Full state reset for logout: closes the socket and clears the applied
   * sequence + seen-event set so a subsequent user never resumes with the
   * previous account's sequence.
   */
  reset() {
    this.stop();
    this.seenEventIds.clear();
    this.resyncPending = false;
    this.attempt = 0;
    this.connectGeneration++;
    localStorage.removeItem(SEQUENCE_KEY);
    useRealtime.setState({ appliedSequence: 0, status: "disconnected", subscribedChannels: [] });
  }

  requestResync() {
    if (this.resyncPending) return;
    this.resyncPending = true;
    void Promise.resolve(resyncHandler()).finally(() => {
      this.resyncPending = false;
      // Resume from the newest state after a full REST resync.
      useRealtime.setState({ appliedSequence: 0 });
      localStorage.removeItem(SEQUENCE_KEY);
      useRealtime.setState({ appliedSequence: lastAppliedSequence() });
    });
  }

  private cleanup() {
    if (this.reconnectTimer !== null) window.clearTimeout(this.reconnectTimer);
    if (this.pingTimer !== null) window.clearInterval(this.pingTimer);
    if (this.pongTimer !== null) window.clearTimeout(this.pongTimer);
    this.reconnectTimer = null;
    this.pingTimer = null;
    this.pongTimer = null;
    this.socket?.close();
    this.socket = null;
    this.attempt = 0;
    this.connecting = false;
    this.connectGeneration++;
  }

  private scheduleReconnect() {
    if (this.closedByUser || this.reconnectTimer !== null) return;
    // Exponential backoff with jitter: 1s, 2s, 4s … capped at 30s.
    const backoff = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * 2 ** this.attempt);
    const jittered = backoff * (0.75 + Math.random() * 0.5);
    this.attempt += 1;
    useRealtime.setState({ status: "connecting" });
    this.reconnectTimer = window.setTimeout(() => {
      this.reconnectTimer = null;
      this.connect();
    }, jittered);
  }

  private async connect() {
    if (this.closedByUser || this.connecting) return;
    this.connecting = true;
    const generation = ++this.connectGeneration;
    useRealtime.setState({ status: "connecting" });
    // The ticket request has no fetch timeout; on a black-holed network it
    // can hang far past the old 30s backoff cap. Cap the ticket phase here;
    // a superseded attempt's late result is discarded via its generation.
    const watchdog = window.setTimeout(() => {
      if (generation !== this.connectGeneration) return;
      this.connecting = false;
      this.scheduleReconnect();
    }, 15_000);
    const settle = () => window.clearTimeout(watchdog);
    let url: string;
    try {
      const { ticket } = await createWebSocketTicket();
      url = buildWebSocketUrl(ticket);
    } catch {
      settle();
      if (generation !== this.connectGeneration) return;
      this.connecting = false;
      this.scheduleReconnect();
      return;
    }
    if (generation !== this.connectGeneration) return; // watchdog superseded us
    // stop() may have run while the ticket request was in flight.
    if (this.closedByUser) {
      settle();
      this.connecting = false;
      return;
    }

    let socket: WebSocket;
    try {
      socket = new WebSocket(url);
    } catch {
      settle();
      this.connecting = false;
      this.scheduleReconnect();
      return;
    }
    settle();
    this.connecting = false;
    this.socket = socket;

    socket.onopen = () => {
      this.attempt = 0;
      useRealtime.setState({ status: "connecting" });
    };

    socket.onmessage = (raw) => this.handleFrame(String(raw.data));

    socket.onclose = () => {
      // Resume race: the pong-timeout kill on a stale socket can land after
      // the wake-up reconnect already opened a new one. Only the current
      // socket may clear the shared reference and timers, and a stale close
      // must not spawn a parallel reconnect chain.
      const current = this.socket === socket;
      if (current) {
        this.socket = null;
        if (this.pingTimer !== null) window.clearInterval(this.pingTimer);
        this.pingTimer = null;
        if (this.pongTimer !== null) window.clearTimeout(this.pongTimer);
        this.pongTimer = null;
      }
      if (!this.closedByUser && (current || this.socket === null)) {
        useRealtime.setState({ status: "disconnected" });
        this.scheduleReconnect();
      }
    };

    socket.onerror = () => {
      // onclose follows; reconnect handled there.
    };
  }

  private send(frame: WsClientFrame) {
    this.socket?.send(JSON.stringify(frame));
  }

  private handleFrame(raw: string) {
    let frame: WsServerFrame;
    try {
      frame = JSON.parse(raw) as WsServerFrame;
    } catch {
      return; // Not contract frames — ignore.
    }

    switch (frame.type) {
      case "server.connected": {
        useRealtime.setState({ status: "connected" });
        const interval = Math.max(5, frame.data.heartbeat_interval_seconds);
        if (this.pingTimer !== null) window.clearInterval(this.pingTimer);
        this.pingTimer = window.setInterval(() => {
          this.send({ type: "client.ping", request_id: crypto.randomUUID(), data: {} });
          // Miss one pong → treat as stale and force reconnect.
          if (this.pongTimer !== null) window.clearTimeout(this.pongTimer);
          this.pongTimer = window.setTimeout(() => this.socket?.close(), interval * 1000);
        }, interval * 1000);
        // Resume from the last applied sequence; server replays and hands off.
        this.send({
          type: "client.resume",
          request_id: crypto.randomUUID(),
          data: { after_sequence: useRealtime.getState().appliedSequence },
        });
        // Channel filters are declarative only; they never expand auth scope.
        this.send({
          type: "client.subscribe",
          request_id: crypto.randomUUID(),
          data: { channels: this.channels.slice(0, 100) },
        });
        break;
      }

      case "server.pong": {
        if (this.pongTimer !== null) {
          window.clearTimeout(this.pongTimer);
          this.pongTimer = null;
        }
        break;
      }

      case "server.subscribed": {
        // Channel filter confirmed; no state change required.
        break;
      }

      case "server.resumed": {
        if (frame.data.has_more) {
          // History continues beyond this page; the replay arrives as
          // serverEvent frames followed by another server.resumed.
          void this.drainReplay(frame.data.after_sequence, frame.data.through_sequence);
        }
        break;
      }

      case "server.ack":
        break;

      case "server.error": {
        if (frame.data.retryable) {
          this.socket?.close(); // triggers reconnect with backoff
        }
        break;
      }

      case "server.resync_required": {
        // History expired → REST is authoritative: full resync, then resume.
        this.requestResync();
        break;
      }

      default: {
        // serverEvent: {message|source|device|delivery} events.
        void this.applyEvent(frame as WsServerEvent);
        break;
      }
    }
  }

  /** REST replay loop used when server.resumed reports has_more. */
  private async drainReplay(after: number, through: number) {
    try {
      let cursor = after;
      for (;;) {
        const page = await replayEvents({ after_sequence: cursor, through_sequence: through, limit: 200 });
        for (const envelope of page.data) {
          await this.applyEvent(envelope as WsServerEvent);
        }
        if (!page.meta.has_more) break;
        const last = page.data.at(-1)?.sequence;
        if (last === undefined) break;
        cursor = last;
      }
    } catch (e) {
      if (e instanceof Error && e.name === "EventCursorExpired") {
        this.requestResync();
        return;
      }
      // Network hiccup during replay — drop the socket; resume happens on reconnect.
      this.socket?.close();
    }
  }

  private async applyEvent(event: WsServerEvent) {
    const state = useRealtime.getState();
    // Idempotency: duplicate delivery by event id.
    if (this.seenEventIds.has(event.id)) {
      this.advanceIfNewer(event.sequence);
      return;
    }
    // Sequence guard: only ever move forward. (Gaps are legal, not loss.)
    if (event.sequence <= state.appliedSequence) return;

    this.seenEventIds.add(event.id);
    if (this.seenEventIds.size > 2000) {
      // Keep the dedupe set bounded; old ids are far below the sequence guard.
      const it = this.seenEventIds.values();
      for (let i = 0; i < 500; i++) this.seenEventIds.delete(it.next().value as string);
    }

    try {
      await eventHandler(event);
    } catch {
      // Application failed: do NOT advance the sequence — the event replays
      // after reconnect (server.resumed from the last applied sequence).
      return;
    }
    this.advanceIfNewer(event.sequence);
  }

  private advanceIfNewer(sequence: number) {
    if (sequence > useRealtime.getState().appliedSequence) {
      useRealtime.setState({ appliedSequence: sequence });
      persistSequence();
    }
  }
}

const engine = new RealtimeEngine();
