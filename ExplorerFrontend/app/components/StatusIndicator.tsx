import SmoothSpinner from './SmoothSpinner';

export type StatusTone = 'success' | 'warning' | 'error' | 'info' | 'neutral' | 'quantum';
export type StatusIcon = 'check' | 'cross' | 'spinner' | 'none';

interface StatusIndicatorProps {
  tone: StatusTone;
  indicator?: StatusIcon;
  size?: 'sm' | 'md';
  children: React.ReactNode;
}

const TONE_STYLES: Record<StatusTone, string> = {
  success: 'text-success',
  warning: 'text-warning',
  error: 'text-error',
  info: 'text-info',
  neutral: 'text-text-muted',
  quantum: 'text-quantum',
};

const SIZE_STYLES = {
  sm: 'text-xs',
  md: 'text-sm',
} as const;

export default function StatusIndicator({
  tone,
  indicator = 'none',
  size = 'sm',
  children,
}: StatusIndicatorProps): JSX.Element {
  const iconClass = size === 'md' ? 'h-3.5 w-3.5' : 'h-3 w-3';
  return (
    <span className={`inline-flex items-center gap-1.5 font-medium ${TONE_STYLES[tone]} ${SIZE_STYLES[size]}`}>
      {indicator === 'spinner' && <SmoothSpinner className={iconClass} />}
      {indicator === 'check' && (
        <svg
          className={`shrink-0 ${iconClass}`}
          viewBox="0 0 16 16"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden="true"
        >
          <path d="M3.25 8.5 6.5 11.75 12.75 4.75" />
        </svg>
      )}
      {indicator === 'cross' && (
        <svg
          className={`shrink-0 ${iconClass}`}
          viewBox="0 0 16 16"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden="true"
        >
          <path d="M4.25 4.25 11.75 11.75M11.75 4.25 4.25 11.75" />
        </svg>
      )}
      <span>{children}</span>
    </span>
  );
}
