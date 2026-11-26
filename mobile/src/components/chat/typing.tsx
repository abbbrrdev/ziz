import { useEffect } from 'react';
import { View } from 'react-native';
import Animated, { FadeIn, FadeOut, useAnimatedStyle, useSharedValue, withDelay, withRepeat, withSequence, withTiming } from 'react-native-reanimated';

import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { useColors } from '@/theme/use-theme';

function Dot({ delay, color }: { delay: number; color: string }) {
  const y = useSharedValue(0);
  useEffect(() => {
    y.value = withDelay(delay, withRepeat(withSequence(withTiming(-4, { duration: 260 }), withTiming(0, { duration: 260 })), -1));
  }, [delay, y]);
  const style = useAnimatedStyle(() => ({ transform: [{ translateY: y.value }], opacity: 0.5 + -y.value / 8 }));
  return <Animated.View style={[{ width: 7, height: 7, borderRadius: 4, backgroundColor: color }, style]} />;
}

// Three animated dots — the only "thinking" signal, same as on the Mac.
export function Typing({ who }: { who?: string }) {
  const c = useColors();
  const t = useT();
  return (
    <Animated.View entering={FadeIn.duration(180)} exiting={FadeOut.duration(120)} style={{ alignSelf: 'flex-start', marginVertical: 4 }} accessibilityLabel={t('typing.a11y', who ?? 'Ziz')}>
      {who ? (
        <Text variant="caption" tone="secondary" style={{ marginLeft: 14, marginBottom: 3 }}>
          {who}
        </Text>
      ) : null}
      <View style={{ flexDirection: 'row', gap: 5, backgroundColor: c.bubbleIn, paddingHorizontal: 14, paddingVertical: 13, borderRadius: 19, borderBottomLeftRadius: 5 }}>
        <Dot delay={0} color={c.textTertiary} />
        <Dot delay={140} color={c.textTertiary} />
        <Dot delay={280} color={c.textTertiary} />
      </View>
    </Animated.View>
  );
}
