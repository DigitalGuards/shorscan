import {
  LIVE_HIDDEN_LINGER_MS,
  LIVE_LINGER_MS,
  LiveConnection,
  type LiveChannel,
  type LiveEnvironment,
  type LiveSignal,
  type LiveStreamHandlers,
} from './liveConnection';

const hashFor = (value: number, variant = 0) =>
  `0x${(value * 16 + variant).toString(16).padStart(128, '0')}`;

function blockData(number: number, variant = 0, txHashes: string[] = []): string {
  return JSON.stringify({
    number,
    hash: hashFor(number, variant),
    timestamp: 1796820960 + number * 60,
    txCount: txHashes.length,
    txHashes,
    txHashesTruncated: false,
  });
}

class FakeStream {
  closed = false;
  readonly url: string;
  private readonly handlers: LiveStreamHandlers;

  constructor(url: string, handlers: LiveStreamHandlers) {
    this.url = url;
    this.handlers = handlers;
  }

  open(): void {
    this.handlers.open();
  }

  block(data: string): void {
    this.handlers.block(data);
  }

  error(closed: boolean): void {
    this.handlers.error(closed);
  }

  close(): void {
    this.closed = true;
  }
}

/** Web Locks for one lock name: one holder, the rest wait in order. Grants a moment later. */
class FakeLocks {
  private busy = false;
  private readonly queue: {
    signal: AbortSignal;
    hold: () => Promise<void>;
    resolve: () => void;
    reject: (reason: unknown) => void;
  }[] = [];

  request = (signal: AbortSignal, hold: () => Promise<void>): Promise<void> =>
    new Promise<void>((resolve, reject) => {
      const entry = { signal, hold, resolve, reject };
      signal.addEventListener('abort', () => {
        const index = this.queue.indexOf(entry);
        if (index < 0) return;
        this.queue.splice(index, 1);
        reject(new Error('AbortError'));
      });
      this.queue.push(entry);
      void Promise.resolve().then(() => {
        this.grant();
      });
    });

  private grant(): void {
    if (this.busy) return;
    const entry = this.queue.shift();
    if (!entry) return;
    this.busy = true;
    void entry.hold().then(() => {
      this.busy = false;
      entry.resolve();
      this.grant();
    });
  }
}

/** BroadcastChannel: copies each message to every other member, a moment later. */
class FakeChannels {
  private readonly members = new Set<{ onMessage: (message: unknown) => void }>();

  open = (onMessage: (message: unknown) => void): LiveChannel => {
    const member = { onMessage };
    this.members.add(member);
    return {
      post: (message) => {
        const copy: unknown = structuredClone(message);
        for (const other of [...this.members]) {
          if (other === member) continue;
          void Promise.resolve().then(() => {
            if (this.members.has(other)) other.onMessage(copy);
          });
        }
      },
      close: () => {
        this.members.delete(member);
      },
    };
  };
}

function tab(browser?: { locks: FakeLocks; channels: FakeChannels }) {
  const streams: FakeStream[] = [];
  const visibilityListeners = new Set<() => void>();
  let visible = true;
  const env: LiveEnvironment = {
    openStream(url, handlers) {
      const stream = new FakeStream(url, handlers);
      streams.push(stream);
      return stream;
    },
    requestLock: browser?.locks.request,
    openChannel: browser?.channels.open,
    isVisible: () => visible,
    onVisibilityChange(listener) {
      visibilityListeners.add(listener);
      return () => {
        visibilityListeners.delete(listener);
      };
    },
    random: () => 0.5,
  };
  const connection = new LiveConnection('/api/live', env);
  const signals: LiveSignal[] = [];
  return {
    connection,
    streams,
    signals,
    listen: () =>
      connection.subscribe((signal) => {
        signals.push(signal);
      }),
    setVisible(value: boolean) {
      visible = value;
      for (const listener of [...visibilityListeners]) listener();
    },
    latest(): FakeStream {
      const stream = streams.at(-1);
      if (!stream) throw new Error('no stream opened');
      return stream;
    },
  };
}

const parsed = (data: string): unknown => JSON.parse(data);

async function settle(): Promise<void> {
  for (let i = 0; i < 20; i += 1) await Promise.resolve();
}

beforeEach(() => {
  jest.useFakeTimers();
});

afterEach(() => {
  jest.useRealTimers();
});

describe('one tab', () => {
  it('opens one stream for every page and reports blocks in order', () => {
    const page = tab();
    const statusChanges = jest.fn();
    page.connection.subscribeStatus(statusChanges);
    page.listen();
    const other: LiveSignal[] = [];
    page.connection.subscribe((signal) => other.push(signal));
    expect(page.streams).toHaveLength(1);
    expect(page.latest().url).toBe('/api/live');

    page.latest().open();
    expect(page.connection.isConnected()).toBe(true);
    expect(statusChanges).toHaveBeenCalledTimes(1);
    page.latest().block(blockData(10));
    page.latest().block(blockData(11));
    page.latest().block(blockData(11)); // the same block twice
    page.latest().block(blockData(13)); // one height missed
    page.latest().block(blockData(13, 1)); // the same height again, new hash
    page.latest().block('{"number":14}'); // malformed

    const summary = page.signals.map((signal) =>
      signal.type === 'block' ? `${signal.block.number}${signal.gap ? ' gap' : ''}` : signal.type
    );
    expect(summary).toEqual(['resync', '10', '11', '13 gap', '13 gap']);
    expect(other).toEqual(page.signals);
  });

  it('keeps the stream for the next page of a navigation, then closes it', () => {
    const page = tab();
    const stop = page.listen();
    page.latest().open();
    stop();
    jest.advanceTimersByTime(LIVE_LINGER_MS - 1);
    const next = page.listen();
    jest.advanceTimersByTime(LIVE_LINGER_MS);
    expect(page.streams).toHaveLength(1);
    expect(page.latest().closed).toBe(false);

    next();
    next(); // a second call changes nothing
    jest.advanceTimersByTime(LIVE_LINGER_MS);
    expect(page.latest().closed).toBe(true);
    expect(page.connection.isConnected()).toBe(false);
  });

  it('lets the stream go while the tab stays hidden and opens a new one on return', () => {
    const page = tab();
    page.listen();
    page.latest().open();

    page.setVisible(false);
    jest.advanceTimersByTime(5_000);
    page.setVisible(true); // a short tab switch keeps the stream
    page.setVisible(false);
    jest.advanceTimersByTime(LIVE_HIDDEN_LINGER_MS - 1);
    expect(page.latest().closed).toBe(false);
    jest.advanceTimersByTime(1);
    expect(page.latest().closed).toBe(true);
    expect(page.connection.isConnected()).toBe(false);

    page.setVisible(true);
    expect(page.streams).toHaveLength(2);
    expect(page.latest().closed).toBe(false);
  });

  it('does not open a stream for a page that loads in a hidden tab', () => {
    const page = tab();
    page.setVisible(false);
    page.listen();
    jest.advanceTimersByTime(60_000);
    expect(page.streams).toHaveLength(0);
    page.setVisible(true);
    expect(page.streams).toHaveLength(1);
  });

  it('retries a refused stream after 5, 10, 20, 40 and 60 s, and resets after a block', () => {
    const page = tab();
    page.listen();
    const waits: number[] = [];
    for (let attempt = 0; attempt < 6; attempt += 1) {
      const failed = page.latest();
      failed.error(true);
      expect(failed.closed).toBe(true);
      const opened = page.streams.length;
      let waited = 0;
      while (page.streams.length === opened) {
        jest.advanceTimersByTime(1_000);
        waited += 1_000;
      }
      waits.push(waited);
    }
    expect(waits).toEqual([5_000, 10_000, 20_000, 40_000, 60_000, 60_000]);

    page.latest().open();
    page.latest().block(blockData(20));
    page.latest().error(true);
    jest.advanceTimersByTime(5_000);
    expect(page.streams).toHaveLength(8);
  });

  it('leaves a dropped stream to the browser, which reconnects by itself', () => {
    const page = tab();
    page.listen();
    page.latest().open();
    page.latest().error(false);
    expect(page.connection.isConnected()).toBe(false);
    jest.advanceTimersByTime(120_000);
    expect(page.streams).toHaveLength(1);
    expect(page.latest().closed).toBe(false);

    page.latest().open();
    expect(page.connection.isConnected()).toBe(true);
    expect(page.signals.filter((signal) => signal.type === 'resync')).toHaveLength(2);
  });

  it('keeps telling the other pages when one page fails', () => {
    const page = tab();
    page.connection.subscribe(() => {
      throw new Error('page failed');
    });
    page.listen();
    page.latest().open();
    expect(page.signals).toEqual([{ type: 'resync' }]);
    expect(() => {
      jest.runOnlyPendingTimers();
    }).toThrow('page failed');
  });

  it('opens its own stream at once without a channel', () => {
    const opened = jest.fn(() => ({ close: () => undefined }));
    const withLocksOnly = new LiveConnection('/api/live', {
      openStream: opened,
      // A lock that is never granted: only a stream opened without it counts here.
      requestLock: () => new Promise<void>(() => undefined),
      isVisible: () => true,
      onVisibilityChange: () => () => undefined,
      random: () => 0.5,
    });
    withLocksOnly.subscribe(() => undefined);
    expect(opened).toHaveBeenCalledTimes(1);
  });

  it('holds its own stream when the browser refuses Web Locks, and never asks again', async () => {
    const streams: FakeStream[] = [];
    const channelClosed = jest.fn();
    const visibilityListeners = new Set<() => void>();
    let visible = true;
    let refusals = 0;
    // A browser that blocks site storage refuses every lock request at once. After five refusals this fake
    // only waits, so a tab that keeps asking fails the count below and cannot hang the test.
    const requestLock = jest.fn(() =>
      refusals++ < 5
        ? Promise.reject(new Error('SecurityError: Access to the Locks API is denied in this context.'))
        : new Promise<void>(() => undefined)
    );
    const refused = new LiveConnection('/api/live', {
      openStream(url, handlers) {
        const stream = new FakeStream(url, handlers);
        streams.push(stream);
        return stream;
      },
      requestLock,
      openChannel: () => ({ post: () => undefined, close: channelClosed }),
      isVisible: () => visible,
      onVisibilityChange(listener) {
        visibilityListeners.add(listener);
        return () => {
          visibilityListeners.delete(listener);
        };
      },
      random: () => 0.5,
    });
    const setVisible = (value: boolean): void => {
      visible = value;
      for (const listener of [...visibilityListeners]) listener();
    };
    const signals: LiveSignal[] = [];
    refused.subscribe((signal) => {
      signals.push(signal);
    });
    await settle();
    expect(requestLock).toHaveBeenCalledTimes(1);
    expect(channelClosed).toHaveBeenCalledTimes(1);
    expect(streams).toHaveLength(1);
    streams[0]?.open();
    streams[0]?.block(blockData(10));
    expect(refused.isConnected()).toBe(true);
    expect(signals.map((signal) => (signal.type === 'block' ? signal.block.number : signal.type))).toEqual([
      'resync',
      10,
    ]);

    // Hidden past the linger and back: the tab opens its own stream again without the lock.
    setVisible(false);
    jest.advanceTimersByTime(LIVE_HIDDEN_LINGER_MS);
    expect(streams[0]?.closed).toBe(true);
    setVisible(true);
    await settle();
    expect(streams).toHaveLength(2);
    expect(requestLock).toHaveBeenCalledTimes(1);
  });
});

describe('several tabs', () => {
  it('shares one stream and hands it over when the holder lets go', async () => {
    const browser = { locks: new FakeLocks(), channels: new FakeChannels() };
    const first = tab(browser);
    const second = tab(browser);
    const stopFirst = first.listen();
    await settle();
    second.listen();
    await settle();
    expect(first.streams).toHaveLength(1);
    expect(second.streams).toHaveLength(0);

    first.latest().open();
    first.latest().block(blockData(30));
    await settle();
    expect(second.connection.isConnected()).toBe(true);
    expect(second.signals).toEqual([
      { type: 'resync' },
      { type: 'block', block: parsed(blockData(30)), gap: false },
    ]);

    stopFirst();
    jest.advanceTimersByTime(LIVE_LINGER_MS);
    await settle();
    expect(first.latest().closed).toBe(true);
    expect(second.connection.isConnected()).toBe(false);
    expect(second.streams).toHaveLength(1);

    second.latest().open();
    second.latest().block(blockData(30)); // the newest block again, already known
    second.latest().block(blockData(31));
    const after = second.signals.slice(2).map((signal) => signal.type);
    expect(after).toEqual(['resync', 'block']);
    expect(second.connection.isConnected()).toBe(true);
  });

  it('gives a new tab the status and newest block at once', async () => {
    const browser = { locks: new FakeLocks(), channels: new FakeChannels() };
    const holder = tab(browser);
    holder.listen();
    await settle();
    holder.latest().open();
    holder.latest().block(blockData(40));
    await settle();

    const late = tab(browser);
    late.listen();
    await settle();
    expect(late.streams).toHaveLength(0);
    expect(late.connection.isConnected()).toBe(true);
    expect(late.signals).toEqual([
      { type: 'block', block: parsed(blockData(40)), gap: false },
    ]);
  });

  it('moves the stream to a visible tab when the holder is hidden', async () => {
    const browser = { locks: new FakeLocks(), channels: new FakeChannels() };
    const first = tab(browser);
    const second = tab(browser);
    first.listen();
    await settle();
    second.listen();
    await settle();
    first.latest().open();

    first.setVisible(false);
    jest.advanceTimersByTime(LIVE_HIDDEN_LINGER_MS);
    await settle();
    expect(first.latest().closed).toBe(true);
    expect(second.streams).toHaveLength(1);

    // The hidden tab still hears the blocks through the channel.
    second.latest().open();
    second.latest().block(blockData(50));
    await settle();
    expect(first.signals.at(-1)).toEqual({
      type: 'block',
      block: parsed(blockData(50)),
      gap: false,
    });
    expect(first.connection.isConnected()).toBe(true);
  });

  it('opens no stream while every tab is hidden', async () => {
    const browser = { locks: new FakeLocks(), channels: new FakeChannels() };
    const only = tab(browser);
    only.listen();
    await settle();
    only.latest().open();
    only.setVisible(false);
    jest.advanceTimersByTime(LIVE_HIDDEN_LINGER_MS);
    await settle();
    expect(only.latest().closed).toBe(true);
    jest.advanceTimersByTime(10 * 60_000);
    await settle();
    expect(only.streams).toHaveLength(1);
  });
});
