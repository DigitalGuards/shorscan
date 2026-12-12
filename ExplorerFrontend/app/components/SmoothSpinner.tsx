export default function SmoothSpinner({
  className = 'h-3.5 w-3.5',
}: {
  className?: string;
}): JSX.Element {
  return (
    <svg
      className={`inline-block shrink-0 animate-[spin_0.9s_linear_infinite] motion-reduce:animate-none ${className}`}
      viewBox="0 0 16 16"
      fill="none"
      aria-hidden="true"
    >
      <circle
        cx="8"
        cy="8"
        r="6"
        stroke="currentColor"
        strokeOpacity="0.2"
        strokeWidth="1.75"
      />
      <path
        d="M14 8a6 6 0 0 0-6-6"
        stroke="currentColor"
        strokeWidth="1.75"
        strokeLinecap="round"
      />
    </svg>
  );
}
