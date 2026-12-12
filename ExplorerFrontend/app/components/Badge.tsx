interface BadgeProps {
  variant: 'success' | 'warning' | 'error' | 'info' | 'neutral' | 'brand' | 'quantum';
  children: React.ReactNode;
  size?: 'sm' | 'md';
}

/* Compact structural tag: flat surface chip with subtle hairline border and
   semantic text ink. Status indicators live in StatusIndicator.tsx. */
const VARIANT_STYLES = {
  success: 'bg-surface-2 text-success border-border',
  warning: 'bg-surface-2 text-warning border-border',
  error: 'bg-surface-2 text-error border-border',
  info: 'bg-surface-2 text-info border-border',
  neutral: 'bg-surface-2 text-text-secondary border-border',
  brand: 'bg-surface-2 text-accent border-border',
  quantum: 'bg-surface-2 text-quantum border-border',
} as const;

const SIZE_STYLES = {
  sm: 'px-2 py-0.5 text-xs',
  md: 'px-2.5 py-1 text-sm',
} as const;

export default function Badge({ variant, children, size = 'sm' }: BadgeProps): JSX.Element {
  return (
    <span
      className={`inline-flex items-center rounded-md font-medium border ${VARIANT_STYLES[variant]} ${SIZE_STYLES[size]}`}
    >
      {children}
    </span>
  );
}
