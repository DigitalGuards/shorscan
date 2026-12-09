'use client';

import { useEffect, useEffectEvent, useSyncExternalStore } from 'react';
import config from '../../../config';
import { LiveConnection, browserLiveEnvironment, type LiveSignal } from './liveConnection';

let shared: LiveConnection | null = null;

/** The browser's one live connection; null on the server and without EventSource. */
function liveConnection(): LiveConnection | null {
  if (typeof window === 'undefined' || typeof EventSource === 'undefined') return null;
  shared ??= new LiveConnection(`${config.handlerUrl}/live`, browserLiveEnvironment());
  return shared;
}

const noop = (): void => undefined;

/** Listens to the live block stream outside React state. Returns the unsubscribe call. */
export function subscribeLiveSignals(listener: (signal: LiveSignal) => void): () => void {
  return liveConnection()?.subscribe(listener) ?? noop;
}

function subscribeStatus(listener: () => void): () => void {
  return liveConnection()?.subscribeStatus(listener) ?? noop;
}

function connectedInBrowser(): boolean {
  return liveConnection()?.isConnected() ?? false;
}

function connectedOnServer(): boolean {
  return false;
}

/**
 * True while this browser receives the live block stream, in this tab or
 * through the tab that holds it. Pages slow their polling while it is true and
 * keep it as the fallback.
 */
export function useLiveConnected(): boolean {
  return useSyncExternalStore(subscribeStatus, connectedInBrowser, connectedOnServer);
}

/** Calls onSignal for every live block event while enabled. */
export function useLiveSignals(onSignal: (signal: LiveSignal) => void, enabled: boolean): void {
  const handleSignal = useEffectEvent(onSignal);
  useEffect(() => {
    if (!enabled) return undefined;
    return subscribeLiveSignals((signal) => {
      handleSignal(signal);
    });
  }, [enabled]);
}
