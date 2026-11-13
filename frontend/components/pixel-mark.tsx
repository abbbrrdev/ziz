type PixelMarkProps = {
  size?: number;
  className?: string;
};

export function PixelMark({ size = 36, className }: PixelMarkProps) {
  return (
    <svg
      aria-hidden="true"
      className={className}
      fill="none"
      height={size}
      viewBox="0 0 32 32"
      width={size}
      xmlns="http://www.w3.org/2000/svg"
    >
      <path d="M8 4h16v4h4v16h-4v4H8v-4H4V8h4V4Z" fill="currentColor" />
      <path d="M8 8h16v16H8V8Z" fill="#13111a" />
      <path d="M10 10h4v6h-4v-6Zm8 0h4v6h-4v-6Z" fill="currentColor" />
      <path d="M12 20h8v2h-8v-2Z" fill="currentColor" />
      <path d="M2 14h2v4H2v-4Zm26 0h2v4h-2v-4Z" fill="currentColor" />
    </svg>
  );
}

export function PixelArrow() {
  return (
    <svg aria-hidden="true" fill="none" height="16" viewBox="0 0 16 16" width="16">
      <path d="M2 7h7V4l5 4-5 4V9H2V7Z" fill="currentColor" />
    </svg>
  );
}

export function PixelSparkle({ className }: { className?: string }) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 24 24">
      <path d="M9 0h6v6h6v12h-6v6H9v-6H3V6h6V0Z" fill="currentColor" />
      <path d="M9 6h6v12H9V6Z" fill="var(--ink)" />
      <path d="M3 9h18v6H3V9Z" fill="var(--ink)" />
    </svg>
  );
}
