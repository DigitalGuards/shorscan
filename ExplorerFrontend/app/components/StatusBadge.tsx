'use client';

import StatusIndicator, { type StatusIcon, type StatusTone } from './StatusIndicator';

const STATUS_META: Record<string, { tone: StatusTone; indicator: StatusIcon }> = {
  finalized: { tone: 'success', indicator: 'check' },
  justified: { tone: 'info', indicator: 'spinner' },
  pending: { tone: 'warning', indicator: 'spinner' },
  proposed: { tone: 'success', indicator: 'check' },
  missed: { tone: 'error', indicator: 'cross' },
};

export default function StatusBadge({ status }: { status: string }): JSX.Element {
  const meta = STATUS_META[status] ?? STATUS_META.pending;
  return (
    <StatusIndicator tone={meta.tone} indicator={meta.indicator}>
      {status.charAt(0).toUpperCase() + status.slice(1)}
    </StatusIndicator>
  );
}
