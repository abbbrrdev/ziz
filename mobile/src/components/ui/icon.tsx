import Svg, { Circle, Path, Rect } from 'react-native-svg';

// Line icons drawn from the concept boards (24×24, round caps).
const icons = {
  back: <Path d="M15 5l-7 7 7 7" />,
  close: <Path d="M6 6l12 12M18 6L6 18" />,
  check: <Path d="M5 12.5l4.5 4.5L19 7" />,
  chevron: <Path d="M9 6l6 6-6 6" />,
  plus: <Path d="M12 5v14M5 12h14" />,
  compose: (
    <>
      <Path d="M4 20h4L19 9l-4-4L4 16v4z" />
      <Path d="M13.5 6.5l4 4" />
    </>
  ),
  search: (
    <>
      <Circle cx={11} cy={11} r={7} />
      <Path d="M20 20l-3.5-3.5" />
    </>
  ),
  phone: <Path d="M5 4h4l2 5-2.5 1.5a11 11 0 005 5L15 13l5 2v4a1 1 0 01-1 1A16 16 0 014 5a1 1 0 011-1z" />,
  phoneDown: <Path d="M3 14.5c5-5 13-5 18 0l-2 2.5-3.5-1.2V13a12 12 0 00-7 0v2.8L5 17z" />,
  mic: (
    <>
      <Rect x={9} y={3} width={6} height={11} rx={3} />
      <Path d="M5 11a7 7 0 0014 0M12 18v3" />
    </>
  ),
  speaker: (
    <>
      <Path d="M4 9h4l5-4v14l-5-4H4z" />
      <Path d="M16.5 8.5a5 5 0 010 7M19 6a8.5 8.5 0 010 12" />
    </>
  ),
  addPerson: (
    <>
      <Circle cx={9} cy={8} r={3.5} />
      <Path d="M3 20c.5-3.5 3-5.5 6-5.5s5.5 2 6 5.5M18 8v6M15 11h6" />
    </>
  ),
  play: <Path d="M7 4l13 8-13 8V4z" />,
  bookmark: <Path d="M6 4h12v16l-6-4-6 4V4z" />,
  send: <Path d="M12 19V5M5.5 11.5L12 5l6.5 6.5" />,
  settings: (
    <>
      <Circle cx={12} cy={12} r={3} />
      <Path d="M19.4 15a1.7 1.7 0 00.3 1.8l.1.1a2 2 0 11-2.8 2.8l-.1-.1a1.7 1.7 0 00-1.8-.3 1.7 1.7 0 00-1 1.5V21a2 2 0 01-4 0v-.1a1.7 1.7 0 00-1.1-1.5 1.7 1.7 0 00-1.8.3l-.1.1a2 2 0 11-2.8-2.8l.1-.1a1.7 1.7 0 00.3-1.8 1.7 1.7 0 00-1.5-1H3a2 2 0 010-4h.1a1.7 1.7 0 001.5-1.1 1.7 1.7 0 00-.3-1.8l-.1-.1a2 2 0 112.8-2.8l.1.1a1.7 1.7 0 001.8.3H9a1.7 1.7 0 001-1.5V3a2 2 0 014 0v.1a1.7 1.7 0 001 1.5 1.7 1.7 0 001.8-.3l.1-.1a2 2 0 112.8 2.8l-.1.1a1.7 1.7 0 00-.3 1.8V9a1.7 1.7 0 001.5 1H21a2 2 0 010 4h-.1a1.7 1.7 0 00-1.5 1z" />
    </>
  ),
  image: (
    <>
      <Rect x={3.5} y={4.5} width={17} height={15} rx={2.5} />
      <Circle cx={9} cy={10} r={1.6} />
      <Path d="M20.5 16l-5-5-8.5 8.5" />
    </>
  ),
  link: (
    <>
      <Path d="M10 14a4 4 0 005.7 0l2.3-2.3a4 4 0 00-5.7-5.7L11 7" />
      <Path d="M14 10a4 4 0 00-5.7 0L6 12.3a4 4 0 005.7 5.7L13 17" />
    </>
  ),
  expand: <Path d="M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5" />,
  bell: (
    <>
      <Path d="M12 3a5 5 0 00-5 5v3.2c0 .9-.3 1.8-.9 2.5L4.5 16h15l-1.6-2.3a4.2 4.2 0 01-.9-2.5V8a5 5 0 00-5-5z" />
      <Path d="M9.5 19a2.5 2.5 0 005 0" />
    </>
  ),
  // skills
  mail: (
    <>
      <Rect x={3} y={6} width={18} height={13} rx={2} />
      <Path d="M3 8l9 6 9-6" />
    </>
  ),
  calendar: (
    <>
      <Rect x={4} y={5} width={16} height={15} rx={2} />
      <Path d="M4 9h16M9 3v4M15 3v4" />
    </>
  ),
  food: <Path d="M7 3v7a2 2 0 004 0V3M9 10v11M16 3c-2 2-2 6 0 8v10" />,
  gov: <Path d="M4 21h16M5 21V10l7-5 7 5v11M9 21v-6h6v6" />,
  doc: (
    <>
      <Path d="M7 3h7l4 4v14H7z" />
      <Path d="M10 12h5M10 16h5" />
    </>
  ),
  grid: (
    <>
      <Rect x={3.5} y={3.5} width={7} height={7} rx={2} />
      <Rect x={13.5} y={3.5} width={7} height={7} rx={2} />
      <Rect x={3.5} y={13.5} width={7} height={7} rx={2} />
      <Path d="M17 13.5v7M13.5 17h7" />
    </>
  ),
  chat: <Path d="M12 3C6.5 3 2 6.8 2 11.5c0 2.6 1.4 4.9 3.6 6.5L5 21l3.8-2c1 .3 2.1.5 3.2.5 5.5 0 10-3.8 10-8.5S17.5 3 12 3z" />,
  star: <Path d="M12 3l2.6 5.4 5.9.8-4.3 4.1 1 5.8L12 16.4 6.8 19.1l1-5.8L3.5 9.2l5.9-.8L12 3z" />,
  // hero emblems
  bolt: <Path d="M13 2L5 14h6l-1 8 8-12h-6l1-8z" />,
  steppe: (
    <>
      <Path d="M4 18c2-6 5-9 8-9s6 3 8 9" />
      <Path d="M9 9l-1-4 3 2 1-3 1 3 3-2-1 4" />
    </>
  ),
  flask: (
    <>
      <Path d="M9 3h6M10 3v6L5 18a2 2 0 002 3h10a2 2 0 002-3l-5-9V3" />
      <Path d="M7.5 14h9" />
    </>
  ),
  pot: (
    <>
      <Path d="M4 11h16a8 8 0 01-16 0z" />
      <Path d="M8 7c0-2 2-2 2-4M13 7c0-2 2-2 2-4" />
    </>
  ),
  rocket: (
    <>
      <Path d="M12 3c3 3 4.5 6 4.5 9.5V17h-9v-4.5C7.5 9 9 6 12 3z" />
      <Path d="M7.5 14l-3 3v2h3M16.5 14l3 3v2h-3M10 21h4" />
      <Circle cx={12} cy={10} r={1.6} />
    </>
  ),
} as const;

export type IconName = keyof typeof icons;

const filled: Partial<Record<IconName, true>> = { play: true };

export function Icon({
  name,
  size = 22,
  color = '#111114',
  strokeWidth = 1.8,
  fill,
}: {
  name: IconName;
  size?: number;
  color?: string;
  strokeWidth?: number;
  fill?: boolean;
}) {
  const solid = fill ?? filled[name] ?? false;
  return (
    <Svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill={solid ? color : 'none'}
      stroke={solid ? 'none' : color}
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round">
      {icons[name]}
    </Svg>
  );
}

// The pixel "Ziz" face — the brand mark used for Ziz itself.
export function ZizMark({ size = 28, fg = '#FFFFFF', bg = '#111114', smile = false }: { size?: number; fg?: string; bg?: string; smile?: boolean }) {
  return (
    <Svg width={size} height={size} viewBox="0 0 16 16">
      <Rect x={2} y={3} width={12} height={10} fill={fg} />
      <Rect x={4} y={5} width={8} height={5} fill={bg} />
      <Rect x={5} y={6} width={2} height={2} fill={fg} />
      <Rect x={9} y={6} width={2} height={2} fill={fg} />
      {smile ? <Rect x={6} y={11} width={4} height={1} fill={bg} /> : null}
    </Svg>
  );
}
