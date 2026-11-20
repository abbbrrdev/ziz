import * as ImagePicker from 'expo-image-picker';
import { Image } from 'expo-image';
import { useState } from 'react';
import { Platform, TextInput, View } from 'react-native';
import Animated, { ZoomIn, ZoomOut } from 'react-native-reanimated';

import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { fonts } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

export type Draft = { text: string; imageUri?: string };

export function Composer({ placeholder, onSend, bottomInset }: { placeholder: string; onSend: (d: Draft) => void; bottomInset: number }) {
  const c = useColors();
  const [text, setText] = useState('');
  const [imageUri, setImageUri] = useState<string>();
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
  }

  return (
    <View style={{ paddingHorizontal: 10, paddingTop: 8, paddingBottom: Math.max(bottomInset, 10) }}>
      {imageUri ? (
        <View style={{ marginLeft: 52, marginBottom: 8, flexDirection: 'row' }}>
          <Image source={{ uri: imageUri }} style={{ width: 72, height: 72, borderRadius: 12 }} contentFit="cover" />
          <Tap onPress={() => setImageUri(undefined)} accessibilityLabel="Убрать фото" style={{ marginLeft: -12, marginTop: -6, width: 24, height: 24, borderRadius: 12, backgroundColor: c.text, alignItems: 'center', justifyContent: 'center' }}>
            <Icon name="close" size={12} color={c.background} strokeWidth={2.6} />
          </Tap>
        </View>
      ) : null}
      <View style={{ flexDirection: 'row', alignItems: 'flex-end', gap: 8 }}>
        <Tap onPress={pick} accessibilityLabel="Прикрепить фото">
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
            rows={1}
            accessibilityLabel={placeholder}
            onSubmitEditing={Platform.OS === 'web' ? send : undefined}
            blurOnSubmit={false}
            submitBehavior={Platform.OS === 'web' ? 'submit' : 'newline'}
            style={{ flex: 1, fontFamily: fonts.regular, fontSize: 16, lineHeight: 21, color: c.text, paddingTop: 11, paddingBottom: 11, maxHeight: 120 }}
          />
          {canSend ? (
            <Animated.View entering={ZoomIn.springify().damping(14)} exiting={ZoomOut.duration(120)} style={{ paddingBottom: 4 }}>
              <Tap haptic onPress={send} accessibilityLabel="Отправить" style={{ width: 36, height: 36, borderRadius: 18, backgroundColor: c.accent, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="send" size={18} color="#FFFFFF" strokeWidth={2.4} />
              </Tap>
            </Animated.View>
          ) : null}
        </Glass>
      </View>
    </View>
  );
}
