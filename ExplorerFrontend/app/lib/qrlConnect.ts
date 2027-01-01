'use client';

import { QRLConnect, ConnectionStatus } from '@qrlwallet/connect';
import type { QRLConnectProvider } from '@qrlwallet/connect';
import { isRecord } from './guards';
import { PAIRING_NAME } from './site';

// Module-level singleton. The QRLConnect constructor announces itself via
// EIP-6963 and opens a relay socket, instantiating twice would double the
// announcements and stomp on the persisted-session storage key. Always go
// through getQrlConnect().
let instance: QRLConnectProvider | null = null;

/**
 * What this page knows about the wallet. A pairing that is saved in the browser
 * says nothing about it: the wallet may have ended that pairing days ago, and
 * nobody tells this browser. Only an answer on this page counts.
 *
 * - `none`: no saved pairing.
 * - `looking`: there is one, and its wallet has not answered yet.
 * - `away`: its wallet did not answer.
 * - `elsewhere`: another tab of this site holds the pairing.
 * - `here`: the wallet has answered on this page. When it falls silent after
 *   that it is asleep (a phone app loses its connection in the background), and
 *   the next request wakes it.
 */
export type WalletPresence = 'none' | 'looking' | 'away' | 'elsewhere' | 'here';

let presence: WalletPresence = 'none';
const watchers = new Set<() => void>();

export function walletPresence(): WalletPresence {
  return presence;
}

/** For useSyncExternalStore: calls back on every change until released. */
export function watchWalletPresence(watcher: () => void): () => void {
  watchers.add(watcher);
  return () => {
    watchers.delete(watcher);
  };
}

function setPresence(next: WalletPresence): void {
  if (next === presence) return;
  presence = next;
  for (const watcher of watchers) watcher();
}

// Registered before any listener of a component, so a component that reads
// walletPresence() in its own listener gets the new value.
function followWallet(qrl: QRLConnectProvider): void {
  setPresence(qrl.hasStoredSession() ? 'looking' : 'none');
  qrl.on('connect', () => {
    setPresence('here');
  });
  qrl.on('disconnect', () => {
    // A reason can arrive late, when a new pairing has already begun.
    if (qrl.getStatus() !== ConnectionStatus.DISCONNECTED) return;
    const reason = qrl.getDisconnectReason();
    if (reason === 'wallet_away') {
      if (presence !== 'here') setPresence('away');
    } else {
      setPresence(reason === 'owned_by_another_tab' ? 'elsewhere' : 'none');
    }
  });
  // The other tab has ended the pairing, so the wallet is in use nowhere.
  window.addEventListener('storage', () => {
    if (presence === 'elsewhere' && !qrl.hasStoredSession()) setPresence('none');
  });
}

/**
 * A fresh pairing code, or null while another tab of this site holds the
 * pairing. Only that tab may end it, so there is no code to show here.
 */
export async function freshPairingCode(qrl: QRLConnectProvider): Promise<string | null> {
  try {
    return await qrl.getConnectionURI();
  } catch (error) {
    if (!isRecord(error) || error.code !== 'owned_by_another_tab') throw error;
    setPresence('elsewhere');
    return null;
  }
}

// Default relay URL: the same backend that hosts the dApp example consumes
// the explorer's host as the relay endpoint, so anyone landing on
// shorscan.com pairs against the same relay that powers qrlwallet.com.
// VITE-style override matches what dapp-example uses.
function getRelayUrl(): string {
  if (typeof window !== 'undefined') {
    // Allow per-deploy override via a global injected at runtime (none today,
    // but cheap insurance for ops). Defaults to qrlwallet.com.
    if (
      '__QRL_RELAY_URL__' in window &&
      typeof window.__QRL_RELAY_URL__ === 'string' &&
      window.__QRL_RELAY_URL__
    ) {
      return window.__QRL_RELAY_URL__;
    }
  }
  return 'https://qrlwallet.com';
}

export function getQrlConnect(): QRLConnectProvider {
  if (instance) return instance;
  if (typeof window === 'undefined') {
    throw new Error('getQrlConnect() called on the server; this module is client-only');
  }
  instance = new QRLConnect({
    dappMetadata: {
      name: PAIRING_NAME,
      url: window.location.origin,
    },
    relayUrl: getRelayUrl(),
    autoReconnect: true,
  });
  followWallet(instance);
  return instance;
}

export { ConnectionStatus };
export type { QRLConnectProvider };
