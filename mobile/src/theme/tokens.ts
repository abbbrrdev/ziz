// Design tokens taken 1:1 from the "Ziz — мобильное приложение" concept
// (iOS · Liquid Glass boards). Light is the reference; dark mirrors it.

export const palette = {
  blue: '#1F5BFF',
  blueSoft: '#EEF3FF',
  green: '#2FA35A',
  red: '#E5484D',
  ink: '#111114',
  white: '#FFFFFF',
};

const light = {
  background: '#FFFFFF',
  groupedBackground: '#F2F2F6',
  card: '#FFFFFF',
  fill: '#F0F0F3',
  segmentTrack: '#E3E3E8',
  separator: '#ECECEF',
  border: '#D5D5DB',
  dashed: '#C9C9D1',
  text: '#111114',
  textSecondary: '#6B6B72',
  textTertiary: '#45454C',
  textMuted: '#A1A1A8',
  bubbleIn: '#ECECEF',
  bubbleInText: '#111114',
  bubbleOut: palette.blue,
  bubbleOutText: '#FFFFFF',
  accent: palette.blue,
  accentSoft: palette.blueSoft,
  success: palette.green,
  danger: palette.red,
  dangerSoft: '#FBE2E2',
  aiBadge: '#111114',
  aiBadgeText: '#FFFFFF',
  glassFallback: 'rgba(255,255,255,0.72)',
  glassBorder: 'rgba(255,255,255,0.75)',
  pressed: 'rgba(17,17,20,0.07)',
};

export type ThemeColors = typeof light;

const dark: ThemeColors = {
  background: '#000000',
  groupedBackground: '#000000',
  card: '#1C1C1F',
  fill: '#1C1C1F',
  segmentTrack: '#2A2A2E',
  separator: '#2A2A2E',
  border: '#3A3A40',
  dashed: '#45454C',
  text: '#F5F5F7',
  textSecondary: '#9A9AA2',
  textTertiary: '#C2C2C8',
  textMuted: '#6B6B72',
  bubbleIn: '#26262A',
  bubbleInText: '#F5F5F7',
  bubbleOut: palette.blue,
  bubbleOutText: '#FFFFFF',
  accent: '#4F7DFF',
  accentSoft: '#16224A',
  success: palette.green,
  danger: palette.red,
  dangerSoft: '#3A1518',
  aiBadge: '#F5F5F7',
  aiBadgeText: '#111114',
  glassFallback: 'rgba(28,28,31,0.72)',
  glassBorder: 'rgba(255,255,255,0.12)',
  pressed: 'rgba(255,255,255,0.08)',
};

export const themes = { light, dark };

// Hero avatar colours from the "Новый герой" picker. `ink` is the
// matching foreground for icons drawn on top of each colour.
export const heroColors = [
  { id: 'blue', name: 'Голубой', bg: '#CFE3FF', ink: '#1446CC' },
  { id: 'yellow', name: 'Жёлтый', bg: '#FFD84D', ink: '#111114' },
  { id: 'sand', name: 'Песочный', bg: '#F3E1D2', ink: '#7A3E14' },
  { id: 'mint', name: 'Мятный', bg: '#D6EEF0', ink: '#11606A' },
  { id: 'pink', name: 'Розовый', bg: '#F7DCE5', ink: '#8C2A4E' },
] as const;

export type HeroColorId = (typeof heroColors)[number]['id'];

export function heroColor(id: string) {
  return heroColors.find((c) => c.id === id) ?? heroColors[0];
}

// Person avatars (initials) — soft tints from the concept.
export const personTints = [
  { bg: '#E7E2F7', ink: '#4B3A8F' },
  { bg: '#DCEFE3', ink: '#1E6B3E' },
  { bg: '#FDE7D2', ink: '#8A4B12' },
  { bg: '#DDEBFA', ink: '#1F4E8C' },
] as const;

export const radius = {
  bubble: 19,
  bubbleTail: 5,
  card: 18,
  group: 12,
  pill: 22,
  segment: 9,
} as const;

export const space = { xs: 4, sm: 8, md: 12, lg: 16, xl: 24 } as const;

export const fonts = {
  regular: 'Onest_400Regular',
  medium: 'Onest_500Medium',
  semibold: 'Onest_600SemiBold',
  bold: 'Onest_700Bold',
} as const;
