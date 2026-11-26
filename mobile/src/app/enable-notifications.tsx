import { router, Stack } from 'expo-router';
import { useEffect, useState } from 'react';
import { Linking, Platform, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { getPermissionStatus, supportsPush, syncPushToken } from '@/lib/push';
import { useSettings } from '@/store/settings';
import { useColors } from '@/theme/use-theme';

// Shown exactly once, right after signing in to a real server — "запрос
// разрешения не при первом запуске, а после входа на сервер с понятным
// экраном". See store/settings.ts's notificationsPromptShown.
export default function EnableNotificationsScreen() {
  const c = useColors();
  const insets = useSafeAreaInsets();
  const t = useT();
  const s = useSettings();
  const [busy, setBusy] = useState(false);
  const [deniedAlready, setDeniedAlready] = useState(false);

  useEffect(() => {
    if (!supportsPush()) {
      finish();
      return;
    }
    getPermissionStatus().then((status) => {
      if (status === 'granted') finish();
      else if (status === 'denied') setDeniedAlready(true);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function finish() {
    s.setNotificationsPromptShown();
    router.back();
  }

  async function allow() {
    setBusy(true);
    try {
      if (s.serverUrl && s.token) await syncPushToken(s.serverUrl, s.token);
    } finally {
      setBusy(false);
      finish();
    }
  }

  const sheet = Platform.OS === 'ios';

  return (
    <View style={{ flex: 1, backgroundColor: c.groupedBackground }}>
      {sheet ? (
        <Stack.Screen options={{ headerTitle: t('notifications.title'), headerLeft: () => null, headerRight: () => null }} />
      ) : null}
      {!sheet ? (
        <View style={{ flexDirection: 'row', alignItems: 'center', paddingHorizontal: 16, paddingTop: insets.top + 8, paddingBottom: 6 }}>
          <Text variant="headline" accessibilityRole="header">
            {t('notifications.title')}
          </Text>
        </View>
      ) : null}

      <View style={{ flex: 1, alignItems: 'center', justifyContent: 'center', paddingHorizontal: 32 }}>
        <Glass style={{ width: 72, height: 72, borderRadius: 36, alignItems: 'center', justifyContent: 'center', marginBottom: 20 }}>
          <Icon name="bell" size={30} color={c.accent} />
        </Glass>
        <Text variant="title" weight="semibold" style={{ textAlign: 'center', marginBottom: 10 }} accessibilityRole="header">
          {t('notifications.heading')}
        </Text>
        <Text variant="callout" tone="secondary" style={{ textAlign: 'center' }}>
          {deniedAlready ? t('notifications.deniedBody') : t('notifications.body')}
        </Text>
      </View>

      <View style={{ paddingHorizontal: 16, paddingBottom: insets.bottom + 16 }}>
        {deniedAlready ? (
          <Tap
            haptic
            scaleTo={0.98}
            onPress={() => {
              Linking.openSettings();
              finish();
            }}
            accessibilityLabel={t('notifications.openSettings')}
            style={{ height: 50, borderRadius: 14, backgroundColor: c.accent, alignItems: 'center', justifyContent: 'center' }}>
            <Text weight="semibold" tone="inverse">
              {t('notifications.openSettings')}
            </Text>
          </Tap>
        ) : (
          <Tap
            haptic
            scaleTo={0.98}
            disabled={busy}
            onPress={allow}
            accessibilityLabel={t('notifications.allow')}
            style={{ height: 50, borderRadius: 14, backgroundColor: c.accent, alignItems: 'center', justifyContent: 'center', opacity: busy ? 0.6 : 1 }}>
            <Text weight="semibold" tone="inverse">
              {t('notifications.allow')}
            </Text>
          </Tap>
        )}
        <Tap scaleTo={0.98} onPress={finish} accessibilityLabel={t('notifications.notNow')} style={{ height: 44, alignItems: 'center', justifyContent: 'center', marginTop: 4 }}>
          <Text tone="secondary">{t('notifications.notNow')}</Text>
        </Tap>
      </View>
    </View>
  );
}
