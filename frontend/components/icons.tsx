type IconProps = { className?: string };

const base = { fill: "none", stroke: "currentColor", strokeLinecap: "round" as const, strokeLinejoin: "round" as const, strokeWidth: 1.8 };

export function SendIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M21 3 3 10.5l7 2.5 2 7L21 3Z" />
      <path d="M12.5 13.5 21 3" />
    </svg>
  );
}

export function ChatIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M4 5h16v11H9l-5 4V5Z" />
    </svg>
  );
}

export function PhoneRingIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M6 3c1 2 1 4 0 6l-2 1c1 4 5 8 9 9l1-2c2-1 4-1 6 0v3c-9 1-16-6-15-15Z" />
    </svg>
  );
}

export function TicketIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M3 8a2 2 0 0 0 0 4v4h18v-4a2 2 0 0 1 0-4V4H3v4Z" />
      <path d="M10 4v16" strokeDasharray="2 3" />
    </svg>
  );
}

export function PollIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M4 20V10M12 20V4M20 20v-7" />
    </svg>
  );
}

export function MailIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M3 6h18v12H3V6Z" />
      <path d="m3 7 9 6 9-6" />
    </svg>
  );
}

export function CalendarIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M4 5h16v15H4V5Z" />
      <path d="M4 9h16M8 3v4M16 3v4" />
      <path d="m8.5 14 2 2 4-4" />
    </svg>
  );
}

export function CursorIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} fill="currentColor" stroke="none" viewBox="0 0 24 24">
      <path d="M5 3 19 12.2 12.4 13.6 9.6 20 5 3Z" />
    </svg>
  );
}

export function CheckIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="m5 12.5 5 5L19 7" />
    </svg>
  );
}

export function ArrowDownIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M12 4v15M6 13l6 6 6-6" />
    </svg>
  );
}

export function ArrowUpRightIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M7 17 17 7M9 7h8v8" />
    </svg>
  );
}

export function ArrowRightIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M5 12h14M13 6l6 6-6 6" />
    </svg>
  );
}

export function LockIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M6 10V7a6 6 0 0 1 12 0v3" />
      <path d="M5 10h14v10H5V10Z" />
    </svg>
  );
}

export function BellIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M6 10a6 6 0 0 1 12 0c0 3 1 5 2 6H4c1-1 2-3 2-6Z" />
      <path d="M9.5 20a2.5 2.5 0 0 0 5 0" />
    </svg>
  );
}

export function DocumentIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M6 2h9l4 4v16H6V2Z" />
      <path d="M15 2v4h4M9 12h7M9 16h7M9 8h3" />
    </svg>
  );
}

export function PlaneIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M3 13.5 21 5l-8.5 18-2-7-7-2.5Z" />
    </svg>
  );
}

export function DeviceMobileIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <rect height="19" rx="2.5" width="12" x="6" y="2.5" />
      <path d="M11 19h2" />
    </svg>
  );
}

export function DesktopIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <rect height="13" rx="1.5" width="20" x="2" y="3" />
      <path d="M8 21h8M12 16v5" />
    </svg>
  );
}

export function WindowGridIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <rect height="8" rx="1.2" width="8" x="3" y="3" />
      <rect height="8" rx="1.2" width="8" x="13" y="3" />
      <rect height="8" rx="1.2" width="8" x="3" y="13" />
      <rect height="8" rx="1.2" width="8" x="13" y="13" />
    </svg>
  );
}

export function BubblesIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M3 5h12v8H9l-4 3v-3H3V5Z" />
      <path d="M13 9h8v7h-2v3l-4-3h-2" />
    </svg>
  );
}

export function TicketSmallIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <rect height="16" rx="2" width="20" x="2" y="4" />
      <path d="M9 8l6 4-6 4V8Z" />
    </svg>
  );
}

export function ForkGlassIcon({ className }: IconProps) {
  return (
    <svg aria-hidden="true" className={className} viewBox="0 0 24 24" {...base}>
      <path d="M3 22V6c0-2.76 1.34-5 3-5M6 1v6M9 1v6M9 7c0 2.76-1.34 5-3 5v9M21 22V8.5C21 5.46 19.2 3 17 3s-4 2.46-4 5.5V22" />
      <path d="M13 13h8" />
    </svg>
  );
}
