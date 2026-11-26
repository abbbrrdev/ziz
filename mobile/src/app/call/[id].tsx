import * as Haptics from 'expo-haptics';
import { router, useLocalSearchParams } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { useEffect, useState } from 'react';
import { Platform, View } from 'react-native';
import Animated, {
  Easing,
  FadeInDown,
  FadeOutUp,
  useAnimatedStyle,
  useSharedValue,
  withRepeat,
  withTiming,
} from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useChat } from '@/api/queries';
import type { Chat } from '@/api/types';
import { Icon, ZizMark, type IconName } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { duration } from '@/lib/format';
import { heroColor } from '@/theme/tokens';

const INK = '#111114';

// Demo lines while the call API is not wired: shown as live captions.
const lines: Record<string, string[]> = {
  volt: [
    '«Отлично! Только не говори "я перфекционист" — эйчары это слышали тысячу раз».',
    '«Расскажи про тот хакатон. Что пошло не так и что ты сделал?»',
    '«Вот! Это и есть провал, которым гордятся. Записываю в нашу легенду».',
  ],
  default: [
    '«Слушаю тебя. Говори спокойно, я никуда не тороплюсь».',
    '«Понял. Давай разберём по шагам».',
    '«Хорошо. Если что-то нужно сделать — скажи, я займусь».',
  ],
};

export default function CallScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const insets = useSafeAreaInsets();
  const t = useT();
  const { data: chat } = useChat(id);
  const [seconds, setSeconds] = useState(0);
  const [muted, setMuted] = useState(false);
  const [speaker, setSpeaker] = useState(true);

  useEffect(() => {
    const timer = setInterval(() => setSeconds((s) => s + 1), 1000);
    return () => clearInterval(timer);
  }, []);

  const tint = chatTint(chat);
  const script = lines[chat?.heroId ?? ''] ?? lines.default;
  const line = script[Math.floor(seconds / 5) % script.length];
  const first = chat?.title.split(' ').slice(-1)[0] ?? '';

  function end() {
    if (Platform.OS !== 'web') Haptics.notificationAsync(Haptics.NotificationFeedbackType.Warning);
    router.back();
  }

  return (
    <View style={{ flex: 1, backgroundColor: tint, alignItems: 'center', paddingTop: insets.top + 40, paddingBottom: insets.bottom + 24, paddingHorizontal: 28 }}>
      <StatusBar style="dark" />
      <Pulse color={INK}>
        <View style={{ width: 120, height: 120, borderRadius: 60, backgroundColor: INK, alignItems: 'center', justifyContent: 'center' }}>
          {chat?.avatar.kind === 'hero' ? (
            <Icon name={chat.avatar.icon} size={58} color={tint} strokeWidth={1.8} />
          ) : (
            <ZizMark size={62} fg="#FFFFFF" bg={INK} />
          )}
        </View>
      </Pulse>
      <Text variant="largeTitle" color={INK} style={{ marginTop: 22, marginBottom: 4, textAlign: 'center' }} accessibilityRole="header">
        {chat?.title ?? ''}
      </Text>
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
        <View style={{ backgroundColor: INK, borderRadius: 5, paddingHorizontal: 6, paddingVertical: 2 }}>
          <Text weight="semibold" color={tint} style={{ fontSize: 11, lineHeight: 14 }}>
            {t('common.ai')}
          </Text>
        </View>
        <Text variant="headline" weight="regular" color={INK} accessibilityLabel={t('call.durationA11y', duration(seconds))}>
          {duration(seconds)}
        </Text>
      </View>

      <View style={{ marginTop: 44, width: '100%', backgroundColor: 'rgba(17,17,20,0.08)', borderRadius: 22, padding: 18, minHeight: 150 }}>
        <Text variant="footnote" weight="semibold" color="rgba(17,17,20,0.66)" style={{ marginBottom: 10 }}>
          {t('call.speaking', first)}
        </Text>
        <Animated.View key={line} entering={FadeInDown.duration(320)} exiting={FadeOutUp.duration(200)}>
          <Text weight="medium" color={INK} style={{ fontSize: 20, lineHeight: 27 }} accessibilityLiveRegion="polite">
            {line}
          </Text>
        </Animated.View>
      </View>
      <Text variant="footnote" color="rgba(17,17,20,0.7)" style={{ marginTop: 12, textAlign: 'center' }}>
        {t('call.noRecording')}
      </Text>

      <View style={{ marginTop: 'auto', width: '100%', gap: 22 }}>
        <View style={{ flexDirection: 'row', justifyContent: 'space-around' }}>
          <CallButton icon="mic" label={muted ? t('call.muted') : t('call.mic')} active={muted} tint={tint} onPress={() => setMuted((m) => !m)} />
          <CallButton icon="speaker" label={t('call.speaker')} active={speaker} tint={tint} onPress={() => setSpeaker((s) => !s)} />
          <CallButton icon="addPerson" label={t('call.addPerson')} tint={tint} onPress={() => {}} />
        </View>
        <View style={{ alignItems: 'center' }}>
          <Tap onPress={end} accessibilityLabel={t('call.endA11y')} style={{ alignItems: 'center', gap: 8 }}>
            <View style={{ width: 68, height: 68, borderRadius: 34, backgroundColor: '#E5484D', alignItems: 'center', justifyContent: 'center' }}>
              <Icon name="phoneDown" size={28} color="#FFFFFF" fill />
            </View>
            <Text variant="footnote" color={INK}>
              {t('call.end')}
            </Text>
          </Tap>
        </View>
      </View>
    </View>
  );
}

function chatTint(chat?: Chat) {
  if (chat?.avatar.kind === 'hero') return heroColor(chat.avatar.color).bg;
  return '#CFE3FF';
}

function CallButton({ icon, label, active, tint, onPress }: { icon: IconName; label: string; active?: boolean; tint: string; onPress: () => void }) {
  return (
    <Tap haptic onPress={onPress} accessibilityLabel={label} accessibilityState={{ selected: !!active }} style={{ alignItems: 'center', gap: 8, width: 84 }}>
      <View
        style={{
          width: 68, height: 68, borderRadius: 34, alignItems: 'center', justifyContent: 'center',
          backgroundColor: active ? INK : 'rgba(17,17,20,0.14)',
          borderWidth: active ? 0 : 1, borderColor: 'rgba(255,255,255,0.45)',
        }}>
        <Icon name={icon} size={26} color={active ? tint : INK} />
      </View>
      <Text variant="footnote" color={INK}>
        {label}
      </Text>
    </Tap>
  );
}

// Soft breathing ring around the avatar while the hero "speaks".
function Pulse({ children, color }: { children: React.ReactNode; color: string }) {
  const p = useSharedValue(0);
  useEffect(() => {
    p.value = withRepeat(withTiming(1, { duration: 1800, easing: Easing.out(Easing.quad) }), -1, false);
  }, [p]);
  const ring = useAnimatedStyle(() => ({ opacity: 0.18 * (1 - p.value), transform: [{ scale: 1 + p.value * 0.45 }] }));
  return (
    <View style={{ alignItems: 'center', justifyContent: 'center' }}>
      <Animated.View style={[{ position: 'absolute', width: 120, height: 120, borderRadius: 60, backgroundColor: color }, ring]} />
      {children}
    </View>
  );
}
