import { BlurView } from 'expo-blur';
import { GlassView, isGlassEffectAPIAvailable, isLiquidGlassAvailable } from 'expo-glass-effect';
import { Platform, StyleSheet, View, type StyleProp, type ViewProps, type ViewStyle } from 'react-native';

import { useColors, useIsDark } from '@/theme/use-theme';

const liquid = Platform.OS === 'ios' && isLiquidGlassAvailable() && isGlassEffectAPIAvailable();

type GlassProps = ViewProps & {
  style?: StyleProp<ViewStyle>;
  tint?: string; // e.g. accent for the "Готово" button
  interactive?: boolean;
};

// iOS 26: real Liquid Glass. Older iOS and web: blur + hairline, like the
// concept's `.glass` class. Android: translucent surface (blur is costly).
export function Glass({ style, tint, interactive, children, ...rest }: GlassProps) {
  const c = useColors();
  const dark = useIsDark();

  if (liquid) {
    return (
      <GlassView {...rest} style={style} tintColor={tint} isInteractive={interactive} glassEffectStyle="regular">
        {children}
      </GlassView>
    );
  }

  const surface: ViewStyle = {
    borderWidth: StyleSheet.hairlineWidth,
    borderColor: tint ? 'rgba(255,255,255,0.35)' : c.glassBorder,
    overflow: 'hidden',
    ...(Platform.OS === 'android' ? { elevation: 2 } : shadow),
  };

  if (tint) {
    return (
      <View {...rest} style={[surface, { backgroundColor: tint }, style]}>
        {children}
      </View>
    );
  }

  if (Platform.OS === 'android') {
    return (
      <View {...rest} style={[surface, { backgroundColor: c.glassFallback }, style]}>
        {children}
      </View>
    );
  }

  return (
    <View {...rest} style={[surface, webStack, style]}>
      <BlurView intensity={40} tint={dark ? 'systemChromeMaterialDark' : 'systemChromeMaterialLight'} style={[StyleSheet.absoluteFill, webBehind]} />
      <View style={[StyleSheet.absoluteFill, webBehind, { backgroundColor: c.glassFallback, opacity: 0.6 }]} />
      {children}
    </View>
  );
}

// On web, absolutely positioned layers paint above static children; keep the
// blur layers behind the content inside the glass's own stacking context.
const webStack: ViewStyle | null = Platform.OS === 'web' ? { zIndex: 0 } : null;
const webBehind: ViewStyle | null = Platform.OS === 'web' ? { zIndex: -1 } : null;

const shadow: ViewStyle = {
  shadowColor: '#111114',
  shadowOpacity: 0.12,
  shadowRadius: 15,
  shadowOffset: { width: 0, height: 10 },
};
