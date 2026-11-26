import { useQueryClient } from '@tanstack/react-query';
import { router, useLocalSearchParams } from 'expo-router';
import { useMemo } from 'react';
import { View } from 'react-native';
import { Gesture, GestureDetector } from 'react-native-gesture-handler';
import Animated, { clamp, useAnimatedStyle, useSharedValue } from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { keys, useSendMessage, type PendingMessage } from '@/api/queries';
import { useSettings } from '@/store/settings';
import { SeatGrid } from '@/components/chat/seatmap';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { useColors } from '@/theme/use-theme';

const MIN_SCALE = 1;
const MAX_SCALE = 4;

// Full-screen zoom for movie_seats' seatmap card (see
// components/chat/seatmap.tsx) — reached only via Link.AppleZoom from that
// card's expand button, so it never needs its own loading state: the
// message (and its rows) is already sitting in the chat's query cache,
// looked up here by id instead of re-fetched. Picking a seat sends the same
// plain-text answer the in-chat card does, then returns to the chat where
// the reply lands normally.
export default function SeatmapScreen() {
  const { id, chatId } = useLocalSearchParams<{ id: string; chatId: string }>();
  const c = useColors();
  const t = useT();
  const insets = useSafeAreaInsets();
  const qc = useQueryClient();
  const mode = useSettings((s) => s.mode);
  const serverUrl = useSettings((s) => s.serverUrl);
  const scope = mode === 'server' ? `server:${serverUrl}` : 'demo';
  const send = useSendMessage(chatId);

  const message = useMemo(() => {
    const list = qc.getQueryData<PendingMessage[]>(keys.messages(scope, chatId));
    return list?.find((m) => m.id === id || m.clientId === id);
  }, [qc, scope, chatId, id]);

  // Same mechanism the in-chat card's onChoice uses (send the tapped seat's
  // plain-text label as the person's next message) — the chat screen behind
  // this one shares the same query cache, so it picks the reply up normally.
  function pick(label: string) {
    send.mutate({ text: label, tempId: `tmp-${Date.now()}` });
    router.back();
  }

  return (
    <View style={{ flex: 1, backgroundColor: c.background }}>
      <View style={{ flexDirection: 'row', alignItems: 'center', paddingTop: insets.top + 8, paddingHorizontal: 14, paddingBottom: 10, gap: 10 }}>
        <Tap onPress={() => router.back()} accessibilityLabel={t('seatmap.close')}>
          <Glass interactive style={{ width: 40, height: 40, borderRadius: 20, alignItems: 'center', justifyContent: 'center' }}>
            <Icon name="close" size={16} color={c.text} strokeWidth={2.2} />
          </Glass>
        </Tap>
        <Text variant="headline" weight="semibold" numberOfLines={1} style={{ flex: 1 }}>
          {message?.type === 'seatmap' ? message.title : t('seatmap.title')}
        </Text>
      </View>

      {message?.type === 'seatmap' && message.rows?.length ? (
        <ZoomableSeatGrid rows={message.rows} onChoice={pick} />
      ) : (
        <View style={{ flex: 1, alignItems: 'center', justifyContent: 'center', padding: 24 }}>
          <Text variant="callout" tone="secondary" style={{ textAlign: 'center' }}>
            {t('seatmap.stale')}
          </Text>
        </View>
      )}
    </View>
  );
}

function ZoomableSeatGrid({ rows, onChoice }: { rows: NonNullable<Extract<PendingMessage, { type: 'seatmap' }>['rows']>; onChoice: (t: string) => void }) {
  const scale = useSharedValue(1);
  const savedScale = useSharedValue(1);
  const translateX = useSharedValue(0);
  const translateY = useSharedValue(0);
  const savedX = useSharedValue(0);
  const savedY = useSharedValue(0);

  const pinch = Gesture.Pinch()
    .onUpdate((e) => {
      scale.value = clamp(savedScale.value * e.scale, MIN_SCALE, MAX_SCALE);
    })
    .onEnd(() => {
      savedScale.value = scale.value;
    });

  const pan = Gesture.Pan()
    .minPointers(1)
    // Require a real drag before pan claims the gesture, so a plain tap on a
    // seat still reaches its own Pressable instead of being eaten as a
    // zero-distance pan.
    .activeOffsetX([-10, 10])
    .activeOffsetY([-10, 10])
    .onUpdate((e) => {
      translateX.value = savedX.value + e.translationX;
      translateY.value = savedY.value + e.translationY;
    })
    .onEnd(() => {
      savedX.value = translateX.value;
      savedY.value = translateY.value;
    });

  const style = useAnimatedStyle(() => ({
    transform: [{ translateX: translateX.value }, { translateY: translateY.value }, { scale: scale.value }],
  }));

  return (
    <GestureDetector gesture={Gesture.Simultaneous(pinch, pan)}>
      <View style={{ flex: 1, overflow: 'hidden', paddingHorizontal: 20 }}>
        <Animated.View style={style}>
          <SeatGrid rows={rows} cellSize={38} gap={6} scrollable={false} onChoice={onChoice} />
        </Animated.View>
      </View>
    </GestureDetector>
  );
}
