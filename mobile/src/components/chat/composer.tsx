import * as ImagePicker from 'expo-image-picker';
import { Image } from 'expo-image';
import { useState } from 'react';
import { Platform, TextInput, View } from 'react-native';
import Animated, { Easing, withTiming, type EntryExitAnimationFunction } from 'react-native-reanimated';

import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { useT } from '@/i18n';
import { fonts } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

export type Draft = { text: string; imageUri?: string };

// A lineHeight tighter than the font's own line box clips the top of
// whichever line sits at the TextInput's top edge (iOS clipsToBounds) — e.g.
// 21 clipped Onest at size 16. 23 gives it enough headroom.
const LINE_HEIGHT = 23;
const V_PADDING = 11;
const MAX_LINES = 5;
const MIN_HEIGHT = LINE_HEIGHT + V_PADDING * 2;
const MAX_HEIGHT = LINE_HEIGHT * MAX_LINES + V_PADDING * 2;

// Plain fade + scale, no spring/overshoot — the send button should simply
// appear and disappear, not bounce.
const SEND_BTN_MS = 150;
const sendBtnEasing = Easing.out(Easing.ease);

const sendBtnEnter: EntryExitAnimationFunction = () => {
  'worklet';
  return {
    initialValues: { opacity: 0, transform: [{ scale: 0.8 }] },
    animations: {
      opacity: withTiming(1, { duration: SEND_BTN_MS, easing: sendBtnEasing }),
      transform: [{ scale: withTiming(1, { duration: SEND_BTN_MS, easing: sendBtnEasing }) }],
    },
  };
};

const sendBtnExit: EntryExitAnimationFunction = () => {
  'worklet';
  return {
    initialValues: { opacity: 1, transform: [{ scale: 1 }] },
    animations: {
      opacity: withTiming(0, { duration: SEND_BTN_MS, easing: sendBtnEasing }),
      transform: [{ scale: withTiming(0.8, { duration: SEND_BTN_MS, easing: sendBtnEasing }) }],
    },
  };
};

export function Composer({ placeholder, onSend, bottomInset }: { placeholder: string; onSend: (d: Draft) => void; bottomInset: number }) {
  const c = useColors();
  const t = useT();
  const [text, setText] = useState('');
  const [imageUri, setImageUri] = useState<string>();
  const [inputHeight, setInputHeight] = useState(MIN_HEIGHT);
  const canSend = text.trim().length > 0 || !!imageUri;

  async function pick() {
    const res = await ImagePicker.launchImageLibraryAsync({ mediaTypes: ['images'], quality: 0.8 });
    if (!res.canceled) setImageUri(res.assets[0]?.uri);
  }

  function send() {
    if (!canSend) return;
    onSend({ text: text.trim(), imageUri });
    setText('');
    setImageUri(undefined);
    // multiline TextInput + maxHeight alone doesn't reliably shrink back on
    // iOS after a programmatic clear — drive height explicitly instead.
    setInputHeight(MIN_HEIGHT);
  }

  return (
    <View style={{ paddingHorizontal: 10, paddingTop: 8, paddingBottom: Math.max(bottomInset, 10) }}>
      {imageUri ? (
        <View style={{ marginLeft: 52, marginBottom: 8, flexDirection: 'row' }}>
          <Image source={{ uri: imageUri }} style={{ width: 72, height: 72, borderRadius: 12 }} contentFit="cover" />
          <Tap onPress={() => setImageUri(undefined)} accessibilityLabel={t('composer.removePhotoA11y')} style={{ marginLeft: -12, marginTop: -6, width: 24, height: 24, borderRadius: 12, backgroundColor: c.text, alignItems: 'center', justifyContent: 'center' }}>
            <Icon name="close" size={12} color={c.background} strokeWidth={2.6} />
          </Tap>
        </View>
      ) : null}
      <View style={{ flexDirection: 'row', alignItems: 'flex-end', gap: 8 }}>
        <Tap onPress={pick} accessibilityLabel={t('composer.attachPhotoA11y')}>
          <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
            <Icon name="plus" size={18} color={c.text} strokeWidth={2.2} />
          </Glass>
        </Tap>
        <Glass style={{ flex: 1, minHeight: 44, borderRadius: 22, flexDirection: 'row', alignItems: 'flex-end', paddingLeft: 16, paddingRight: 4 }}>
          <TextInput
            value={text}
            onChangeText={setText}
            placeholder={placeholder}
            placeholderTextColor={c.textSecondary}
            multiline
            accessibilityLabel={placeholder}
            onSubmitEditing={Platform.OS === 'web' ? send : undefined}
            blurOnSubmit={false}
            submitBehavior={Platform.OS === 'web' ? 'submit' : 'newline'}
            onContentSizeChange={(e) => {
              const next = Math.min(Math.max(e.nativeEvent.contentSize.height + V_PADDING * 2, MIN_HEIGHT), MAX_HEIGHT);
              setInputHeight(next);
            }}
            style={{
              flex: 1,
              fontFamily: fonts.regular,
              fontSize: 16,
              lineHeight: LINE_HEIGHT,
              color: c.text,
              paddingTop: V_PADDING,
              paddingBottom: V_PADDING,
              height: inputHeight,
            }}
          />
          {canSend ? (
            <Animated.View entering={sendBtnEnter} exiting={sendBtnExit} style={{ paddingBottom: 4 }}>
              <Tap haptic onPress={send} accessibilityLabel={t('composer.sendA11y')} style={{ width: 36, height: 36, borderRadius: 18, backgroundColor: c.accent, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="send" size={18} color="#FFFFFF" strokeWidth={2.4} />
              </Tap>
            </Animated.View>
          ) : null}
        </Glass>
      </View>
    </View>
  );
}
