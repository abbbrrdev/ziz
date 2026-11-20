import { Text as RNText, type TextProps, type TextStyle } from 'react-native';

import { fonts } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

type Variant = 'largeTitle' | 'title' | 'headline' | 'body' | 'callout' | 'subhead' | 'footnote' | 'caption';
type Weight = 'regular' | 'medium' | 'semibold' | 'bold';
type Tone = 'primary' | 'secondary' | 'tertiary' | 'accent' | 'inverse' | 'danger';

// Sizes follow the concept (iOS text styles, Onest).
const variants: Record<Variant, TextStyle & { weight: Weight }> = {
  largeTitle: { fontSize: 34, lineHeight: 41, letterSpacing: -0.5, weight: 'bold' },
  title: { fontSize: 22, lineHeight: 28, letterSpacing: -0.3, weight: 'bold' },
  headline: { fontSize: 17, lineHeight: 22, weight: 'semibold' },
  body: { fontSize: 16, lineHeight: 21.6, weight: 'regular' },
  callout: { fontSize: 15, lineHeight: 20, weight: 'regular' },
  subhead: { fontSize: 14, lineHeight: 19, weight: 'regular' },
  footnote: { fontSize: 13, lineHeight: 17.5, weight: 'regular' },
  caption: { fontSize: 12, lineHeight: 16, weight: 'regular' },
};

export function Text({
  variant = 'body',
  weight,
  tone = 'primary',
  color,
  style,
  ...rest
}: TextProps & { variant?: Variant; weight?: Weight; tone?: Tone; color?: string }) {
  const c = useColors();
  const { weight: defaultWeight, ...base } = variants[variant];
  const toneColor = {
    primary: c.text,
    secondary: c.textSecondary,
    tertiary: c.textTertiary,
    accent: c.accent,
    inverse: '#FFFFFF',
    danger: c.danger,
  }[tone];
  return (
    <RNText
      {...rest}
      style={[base, { fontFamily: fonts[weight ?? defaultWeight], color: color ?? toneColor }, style]}
    />
  );
}
