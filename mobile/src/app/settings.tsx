import { useQueryClient } from '@tanstack/react-query';
import Constants from 'expo-constants';
import { Link, router, Stack } from 'expo-router';
import { Platform, ScrollView, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Group, Row, SectionLabel } from '@/components/ui/controls';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Segmented } from '@/components/ui/segmented';
import { Text } from '@/components/ui/text';
import { useSettings, type Appearance } from '@/store/settings';
import { useColors } from '@/theme/use-theme';

export default function SettingsScreen() {
  const c = useColors();
  const insets = useSafeAreaInsets();
  const qc = useQueryClient();
  const s = useSettings();

  const connected = s.mode === 'server' && !!s.token;
  const sheet = Platform.OS === 'ios';

  return (
    <View style={{ flex: 1, backgroundColor: c.groupedBackground }}>
      {sheet ? (
        <Stack.Screen
          options={{
            headerTitle: 'Настройки',
            headerLeft: () => null,
            headerRight: () => (
              <Tap onPress={() => router.back()} accessibilityLabel="Закрыть">
                <Glass interactive style={{ width: 36, height: 36, borderRadius: 18, alignItems: 'center', justifyContent: 'center' }}>
                  <Icon name="close" size={14} color={c.text} strokeWidth={2.4} />
                </Glass>
              </Tap>
            ),
          }}
        />
      ) : null}
      {!sheet ? (
        <View style={{ flexDirection: 'row', alignItems: 'center', paddingHorizontal: 16, paddingTop: insets.top + 8, paddingBottom: 6 }}>
          <View style={{ flex: 1 }} />
          <Text variant="headline" accessibilityRole="header">
            Настройки
          </Text>
          <View style={{ flex: 1, alignItems: 'flex-end' }}>
            <Tap onPress={() => router.back()} accessibilityLabel="Закрыть">
              <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="close" size={16} color={c.text} strokeWidth={2.4} />
              </Glass>
            </Tap>
          </View>
        </View>
      ) : null}

      <ScrollView contentContainerStyle={{ paddingBottom: insets.bottom + 32 }}>
        <SectionLabel>ОФОРМЛЕНИЕ</SectionLabel>
        <Segmented<Appearance>
          grouped
          label="Тема"
          value={s.appearance}
          onChange={s.setAppearance}
          options={[
            { value: 'system', label: 'Как в системе' },
            { value: 'light', label: 'Светлая' },
            { value: 'dark', label: 'Тёмная' },
          ]}
          style={{ marginHorizontal: 16 }}
        />

        <SectionLabel>СЕРВЕР ZIZ</SectionLabel>
        {connected ? (
          <Group>
            <Row title="Подключено" detail={s.serverUrl.replace(/^https?:\/\//, '')} />
            <Tap scaleTo={1} onPress={() => { s.signOut(); qc.clear(); }} accessibilityLabel="Выйти">
              <View style={{ minHeight: 46, paddingHorizontal: 16, justifyContent: 'center' }}>
                <Text tone="danger">Выйти</Text>
              </View>
            </Tap>
          </Group>
        ) : (
          <Link href="/sign-in" asChild>
            <Link.AppleZoom>
              <Tap scaleTo={1} accessibilityLabel="Войти на свой сервер Ziz">
                <Group>
                  <Row title="Войти на свой сервер" detail="Демо" right={<Icon name="chevron" size={14} color={c.textMuted} strokeWidth={2.2} />} last />
                </Group>
              </Tap>
            </Link.AppleZoom>
          </Link>
        )}

        <SectionLabel>О ПРИЛОЖЕНИИ</SectionLabel>
        <Group>
          <Row title="Режим" detail={connected ? 'Свой сервер' : 'Демо'} />
          <Row title="Версия" detail={Constants.expoConfig?.version ?? '—'} last />
        </Group>
      </ScrollView>
    </View>
  );
}
