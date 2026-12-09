import { isRecord } from '../guards';
import { liveBlockFrom, parseLiveBlock, type LiveBlock } from './liveBlock';

/**
 * What a page hears from the live block stream.
 * - block: a block the explorer has just completed. `gap` is true when this tab
 *   may have missed something before it (a jump in height, or the same or a lower
 *   height again after a reorganisation).
 * - resync: the stream (re)connected. Anything may have changed unseen.
 * A page that follows one transaction checks it once on a resync or a gap.
 */
export type LiveSignal = { type: 'block'; block: LiveBlock; gap: boolean } | { type: 'resync' };

/** Messages between the tab that holds the stream and the other tabs. */
export type LiveMessage =
  | { kind: 'block'; block: LiveBlock }
  | { kind: 'status'; connected: boolean }
  | { kind: 'resync' }
  | { kind: 'hello' };

export interface LiveStreamHandlers {
  open(): void;
  /** One `block` event, with the raw event data. */
  block(data: unknown): void;
  /**
   * `closed`: the browser gave up on the stream (the server refused it or the
   * request failed) and will not try again. Otherwise the browser reconnects by
   * itself and asks the server to replay what was missed (Last-Event-ID).
   */
  error(closed: boolean): void;
}

export interface LiveStream {
  close(): void;
}

export interface LiveChannel {
  post(message: LiveMessage): void;
  close(): void;
}

/** The browser features the connection relies on, replaceable in tests. */
export interface LiveEnvironment {
  openStream(url: string, handlers: LiveStreamHandlers): LiveStream;
  /**
   * Waits for the browser-wide stream lock, calls `hold`, and keeps the lock
   * until the promise from `hold` settles. Rejects when `signal` aborts while
   * waiting. Without it (or without openChannel) every tab opens its own stream.
   */
  requestLock?: (signal: AbortSignal, hold: () => Promise<void>) => Promise<void>;
  /** Carries the stream holder's events to the other tabs. */
  openChannel?: (onMessage: (message: unknown) => void) => LiveChannel;
  isVisible(): boolean;
  onVisibilityChange(listener: () => void): () => void;
  random(): number;
}

/** No page in the tab listens any more: keep the stream this long for the next page of a navigation. */
export const LIVE_LINGER_MS = 3_000;
/** The tab is hidden: keep the stream through a short tab switch, then let another tab or nobody hold it. */
export const LIVE_HIDDEN_LINGER_MS = 15_000;
/** After the browser gave up on the stream: wait 5 s, doubling up to 60 s, each scaled by 0.5 to 1.5. */
export const LIVE_RETRY_BASE_MS = 5_000;
export const LIVE_RETRY_MAX_MS = 60_000;
const MAX_RETRY_STEP = 4;
/** Blocks remembered per tab to drop the copies that reach it twice (own stream and channel). */
const SEEN_LIMIT = 64;

export const LIVE_LOCK_NAME = 'shorscan-live-stream-v1';
export const LIVE_CHANNEL_NAME = 'shorscan-live-stream-v1';

function messageFrom(value: unknown): LiveMessage | null {
  if (!isRecord(value)) return null;
  switch (value.kind) {
    case 'block': {
      const block = liveBlockFrom(value.block);
      return block ? { kind: 'block', block } : null;
    }
    case 'status':
      return typeof value.connected === 'boolean'
        ? { kind: 'status', connected: value.connected }
        : null;
    case 'resync':
      return { kind: 'resync' };
    case 'hello':
      return { kind: 'hello' };
    default:
      return null;
  }
}

interface Lease {
  abort: AbortController;
  release: (() => void) | null;
}

/**
 * One live block stream for the whole browser. The tab that holds the lock
 * opens the EventSource and passes every event to the other tabs over a
 * BroadcastChannel. Only a visible tab with a listening page asks for the lock,
 * and a hidden one gives it up after a short grace period, so a browser with
 * many tabs holds one stream, and none while all its explorer tabs are hidden.
 * Without Web Locks or BroadcastChannel each such tab opens its own.
 */
export class LiveConnection {
  private readonly url: string;
  private readonly env: LiveEnvironment;
  private readonly listeners = new Set<(signal: LiveSignal) => void>();
  private readonly statusListeners = new Set<() => void>();
  private connected = false;
  private lastBlock: LiveBlock | null = null;
  private readonly seen: string[] = [];
  private channel: LiveChannel | null = null;
  private stopWatchingVisibility: (() => void) | null = null;
  /** Set while this tab holds the stream or waits for the lock. */
  private lease: Lease | null = null;
  private leading = false;
  /** Set once the lock request failed: this tab keeps its own stream and shares nothing. */
  private solo = false;
  private stream: LiveStream | null = null;
  private streamToken: object | null = null;
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private retryStep = 0;
  private lingerTimer: ReturnType<typeof setTimeout> | null = null;

  constructor(url: string, env: LiveEnvironment) {
    this.url = url;
    this.env = env;
  }

  subscribe(listener: (signal: LiveSignal) => void): () => void {
    this.listeners.add(listener);
    this.update();
    let subscribed = true;
    return () => {
      if (!subscribed) return;
      subscribed = false;
      this.listeners.delete(listener);
      this.update();
    };
  }

  subscribeStatus(listener: () => void): () => void {
    this.statusListeners.add(listener);
    return () => {
      this.statusListeners.delete(listener);
    };
  }

  /** True while this tab, or the tab that holds the stream for it, is connected. */
  isConnected(): boolean {
    return this.connected;
  }

  private update(): void {
    const listening = this.listeners.size > 0;
    if (listening) this.attach();
    if (listening && this.env.isVisible()) {
      this.clearLinger();
      if (!this.lease) this.lead();
      return;
    }
    if (!this.lease) {
      if (!listening) {
        this.clearLinger();
        this.detach();
      }
      return;
    }
    if (this.lingerTimer !== null) return;
    this.lingerTimer = setTimeout(
      () => {
        this.lingerTimer = null;
        if (this.listeners.size > 0 && this.env.isVisible()) return;
        this.resign();
        if (this.listeners.size === 0) this.detach();
      },
      listening ? LIVE_HIDDEN_LINGER_MS : LIVE_LINGER_MS
    );
  }

  private attach(): void {
    this.stopWatchingVisibility ??= this.env.onVisibilityChange(() => {
      this.update();
    });
    if (this.channel || this.solo || !this.env.openChannel || !this.env.requestLock) return;
    this.channel = this.env.openChannel((message) => {
      this.onMessage(message);
    });
    // The holder, if another tab, answers with its status and latest block.
    this.channel.post({ kind: 'hello' });
  }

  private detach(): void {
    this.stopWatchingVisibility?.();
    this.stopWatchingVisibility = null;
    this.channel?.close();
    this.channel = null;
    this.lastBlock = null;
    this.seen.length = 0;
    this.setConnected(false);
  }

  private lead(): void {
    const lease: Lease = { abort: new AbortController(), release: null };
    this.lease = lease;
    const { requestLock } = this.env;
    if (this.solo || !requestLock || !this.channel) {
      this.startLeading();
      return;
    }
    void requestLock(
      lease.abort.signal,
      () =>
        new Promise<void>((resolve) => {
          lease.release = resolve;
          if (this.lease === lease) this.startLeading();
          else resolve();
        })
    )
      .catch(() => undefined)
      .finally(() => {
        if (this.lease !== lease) return;
        // The request failed or ended on its own, for example in a browser that refuses Web Locks once site
        // storage is blocked. Asking again would fail the same way at once and freeze the page in a loop, so
        // this tab stops sharing and holds its own stream from now on.
        this.lease = null;
        this.stopLeading();
        this.solo = true;
        this.channel?.close();
        this.channel = null;
        this.update();
      });
  }

  private resign(): void {
    const lease = this.lease;
    if (!lease) return;
    this.lease = null;
    lease.abort.abort();
    lease.release?.();
    this.stopLeading();
  }

  private startLeading(): void {
    this.leading = true;
    this.retryStep = 0;
    // From now on only this tab's own stream counts; the last holder's status may still be in transit.
    this.setConnected(false);
    this.openStream();
  }

  private stopLeading(): void {
    if (!this.leading) return;
    this.leading = false;
    this.closeStream();
    this.setConnected(false);
    this.post({ kind: 'status', connected: false });
  }

  private openStream(): void {
    this.clearRetry();
    const token = {};
    this.streamToken = token;
    const current = (): boolean => this.streamToken === token;
    this.stream = this.env.openStream(this.url, {
      open: () => {
        if (!current()) return;
        this.setConnected(true);
        this.post({ kind: 'status', connected: true });
        this.post({ kind: 'resync' });
        this.emit({ type: 'resync' });
      },
      block: (data) => {
        if (!current()) return;
        const block = parseLiveBlock(data);
        if (!block) return;
        this.retryStep = 0;
        this.post({ kind: 'block', block });
        this.receive(block);
      },
      error: (closed) => {
        if (!current()) return;
        this.setConnected(false);
        this.post({ kind: 'status', connected: false });
        if (!closed) return;
        this.closeStream();
        this.scheduleRetry();
      },
    });
  }

  private closeStream(): void {
    this.clearRetry();
    this.streamToken = null;
    const stream = this.stream;
    this.stream = null;
    stream?.close();
  }

  private scheduleRetry(): void {
    const ceiling = Math.min(LIVE_RETRY_MAX_MS, LIVE_RETRY_BASE_MS * 2 ** this.retryStep);
    this.retryStep = Math.min(this.retryStep + 1, MAX_RETRY_STEP);
    this.retryTimer = setTimeout(
      () => {
        this.retryTimer = null;
        if (this.leading && !this.stream) this.openStream();
      },
      Math.round(ceiling * (0.5 + this.env.random()))
    );
  }

  private clearRetry(): void {
    if (this.retryTimer === null) return;
    clearTimeout(this.retryTimer);
    this.retryTimer = null;
  }

  private clearLinger(): void {
    if (this.lingerTimer === null) return;
    clearTimeout(this.lingerTimer);
    this.lingerTimer = null;
  }

  private onMessage(raw: unknown): void {
    const message = messageFrom(raw);
    if (!message) return;
    switch (message.kind) {
      case 'hello':
        if (!this.leading) return;
        this.post({ kind: 'status', connected: this.connected });
        if (this.lastBlock) this.post({ kind: 'block', block: this.lastBlock });
        return;
      case 'block':
        this.receive(message.block);
        return;
      case 'status':
        if (!this.leading) this.setConnected(message.connected);
        return;
      case 'resync':
        if (!this.leading) this.emit({ type: 'resync' });
        return;
    }
  }

  private receive(block: LiveBlock): void {
    const key = `${block.number}:${block.hash}`;
    if (this.seen.includes(key)) return;
    this.seen.push(key);
    if (this.seen.length > SEEN_LIMIT) this.seen.shift();
    const last = this.lastBlock;
    this.lastBlock = block;
    this.emit({ type: 'block', block, gap: last !== null && block.number !== last.number + 1 });
  }

  private post(message: LiveMessage): void {
    this.channel?.post(message);
  }

  private emit(signal: LiveSignal): void {
    for (const listener of [...this.listeners]) {
      try {
        listener(signal);
      } catch (error) {
        // One failing page must not stop the others; the error still reaches the console.
        setTimeout(() => {
          throw error;
        }, 0);
      }
    }
  }

  private setConnected(value: boolean): void {
    if (this.connected === value) return;
    this.connected = value;
    for (const listener of [...this.statusListeners]) listener();
  }
}

/** The real browser features. Call only in the browser. */
export function browserLiveEnvironment(): LiveEnvironment {
  const locks = 'locks' in navigator ? navigator.locks : null;
  return {
    openStream(url, handlers) {
      const source = new EventSource(url);
      source.onopen = () => {
        handlers.open();
      };
      source.onerror = () => {
        handlers.error(source.readyState === EventSource.CLOSED);
      };
      source.addEventListener('block', (event) => {
        handlers.block(event.data);
      });
      return {
        close: () => {
          source.close();
        },
      };
    },
    requestLock: locks
      ? (signal, hold) => locks.request(LIVE_LOCK_NAME, { signal }, hold)
      : undefined,
    openChannel:
      typeof BroadcastChannel === 'undefined'
        ? undefined
        : (onMessage) => {
            const channel = new BroadcastChannel(LIVE_CHANNEL_NAME);
            channel.onmessage = (event) => {
              onMessage(event.data);
            };
            return {
              post: (message) => {
                channel.postMessage(message);
              },
              close: () => {
                channel.close();
              },
            };
          },
    isVisible: () => document.visibilityState === 'visible',
    onVisibilityChange(listener) {
      document.addEventListener('visibilitychange', listener);
      return () => {
        document.removeEventListener('visibilitychange', listener);
      };
    },
    random: Math.random,
  };
}
