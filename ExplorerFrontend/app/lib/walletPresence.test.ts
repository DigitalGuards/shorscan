import { afterEach, beforeEach, describe, expect, it, jest } from '@jest/globals';

type Status = 'connected' | 'disconnected' | 'waiting';
type Reason = 'wallet_away' | 'owned_by_another_tab' | 'session_not_restorable' | null;

// The library as the page sees it: a saved pairing or none, a status, and a
// reason that counts only while the status is "disconnected".
class FakeConnect {
  static saved = false;
  static last: FakeConnect | null = null;
  status: Status = 'disconnected';
  reason: Reason = null;
  refusal: Error | null = null;
  private readonly listeners = new Map<string, Array<() => void>>();

  constructor() {
    FakeConnect.last = this;
  }
  on(event: string, listener: () => void): this {
    this.listeners.set(event, [...(this.listeners.get(event) ?? []), listener]);
    return this;
  }
  hasStoredSession(): boolean {
    return FakeConnect.saved;
  }
  getConnectionURI(): Promise<string> {
    return this.refusal ? Promise.reject(this.refusal) : Promise.resolve('a fresh code');
  }
  getStatus(): Status {
    return this.status;
  }
  getDisconnectReason(): Reason {
    return this.status === 'disconnected' ? this.reason : null;
  }
  tell(event: 'connect' | 'disconnect', status: Status, reason: Reason = null): void {
    this.status = status;
    this.reason = reason;
    for (const listener of this.listeners.get(event) ?? []) listener();
  }
}

jest.mock('@qrlwallet/connect', () => ({
  QRLConnect: FakeConnect,
  ConnectionStatus: { CONNECTED: 'connected', DISCONNECTED: 'disconnected', WAITING: 'waiting' },
}));

async function openPage(saved: boolean) {
  jest.resetModules();
  FakeConnect.saved = saved;
  const page = await import('./qrlConnect');
  page.getQrlConnect();
  const library = FakeConnect.last;
  if (!library) throw new Error('the page made no connection object');
  return { page, library };
}

const onWindow = new Map<string, () => void>();

describe('what a page knows about the wallet', () => {
  beforeEach(() => {
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: {
        location: { origin: 'https://explorer.example' },
        addEventListener: (event: string, listener: () => void) => onWindow.set(event, listener),
      },
    });
  });
  afterEach(() => {
    Reflect.deleteProperty(globalThis, 'window');
    onWindow.clear();
  });

  it('knows no wallet without a saved pairing', async () => {
    const { page } = await openPage(false);
    expect(page.walletPresence()).toBe('none');
  });

  it('counts a saved pairing only after the wallet has answered on this page', async () => {
    const { page, library } = await openPage(true);
    expect(page.walletPresence()).toBe('looking');
    library.tell('connect', 'connected');
    expect(page.walletPresence()).toBe('here');
  });

  it('says so when the wallet does not answer, and when it comes back', async () => {
    const { page, library } = await openPage(true);
    library.tell('disconnect', 'disconnected', 'wallet_away');
    expect(page.walletPresence()).toBe('away');
    library.tell('connect', 'connected');
    expect(page.walletPresence()).toBe('here');
  });

  it('keeps a wallet that falls asleep after it has answered', async () => {
    const { page, library } = await openPage(true);
    library.tell('connect', 'connected');
    library.tell('disconnect', 'disconnected', 'wallet_away');
    expect(page.walletPresence()).toBe('here');
  });

  it('tells another tab from a silent wallet', async () => {
    const { page, library } = await openPage(true);
    library.tell('disconnect', 'disconnected', 'owned_by_another_tab');
    expect(page.walletPresence()).toBe('elsewhere');
  });

  it('follows the other tab when that one ends its pairing', async () => {
    const { page, library } = await openPage(true);
    library.tell('disconnect', 'disconnected', 'owned_by_another_tab');
    onWindow.get('storage')?.();
    expect(page.walletPresence()).toBe('elsewhere');
    FakeConnect.saved = false;
    onWindow.get('storage')?.();
    expect(page.walletPresence()).toBe('none');
  });

  it('gives a fresh pairing code, and none while another tab holds the pairing', async () => {
    const { page, library } = await openPage(false);
    const qrl = page.getQrlConnect();
    await expect(page.freshPairingCode(qrl)).resolves.toBe('a fresh code');
    library.refusal = new Error('offline');
    await expect(page.freshPairingCode(qrl)).rejects.toThrow('offline');
    expect(page.walletPresence()).toBe('none');
    library.refusal = Object.assign(new Error('paired'), { code: 'owned_by_another_tab' });
    await expect(page.freshPairingCode(qrl)).resolves.toBeNull();
    expect(page.walletPresence()).toBe('elsewhere');
  });

  it.each<Reason>([null, 'session_not_restorable'])(
    'forgets a pairing that has ended (reason %s)',
    async (reason) => {
      const { page, library } = await openPage(true);
      library.tell('connect', 'connected');
      library.tell('disconnect', 'disconnected', reason);
      expect(page.walletPresence()).toBe('none');
    },
  );

  it('tells a watcher about changes only, and only until it is released', async () => {
    const { page, library } = await openPage(true);
    const heard: string[] = [];
    const release = page.watchWalletPresence(() => heard.push(page.walletPresence()));
    library.tell('disconnect', 'disconnected', 'wallet_away');
    library.tell('disconnect', 'disconnected', 'wallet_away');
    library.tell('connect', 'connected');
    release();
    library.tell('disconnect', 'disconnected');
    expect(heard).toEqual(['away', 'here']);
    expect(page.walletPresence()).toBe('none');
  });

  it('ignores a reason that arrives while a new pairing is under way', async () => {
    const { page, library } = await openPage(true);
    library.tell('disconnect', 'waiting', 'session_not_restorable');
    expect(page.walletPresence()).toBe('looking');
  });
});
