import { useQueryClient } from '@tanstack/react-query';
import Constants from 'expo-constants';
import { Link, router, Stack } from 'expo-router';
import { useEffect, useState } from 'react';
import { Linking, Platform, ScrollView, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Group, Row, SectionLabel } from '@/components/ui/controls';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Segmented } from '@/components/ui/segmented';
import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { forgetPushToken, getPermissionStatus, supportsPush, syncPushToken } from '@/lib/push';
import { auth } from '@/api/http';
import { useSettings, type Appearance, type LanguageSetting } from '@/store/settings';
import { useColors } from '@/theme/use-theme';

type NotifStatus = 'granted' | 'denied' | 'undetermined' | 'unsupported';

export default function SettingsScreen() {
  const c = useColors();
  const insets = useSafeAreaInsets();
  const qc = useQueryClient();
  const s = useSettings();
  const t = useT();
  const [notifStatus, setNotifStatus] = useState<NotifStatus>('unsupported');

  const connected = s.mode === 'server' && !!s.token;
  const sheet = Platform.OS === 'ios';

  useEffect(() => {
    if (!connected) return;
    getPermissionStatus().then(setNotifStatus);
  }, [connected]);

  async function onNotificationsPress() {
    if (!s.serverUrl || !s.token) return;
    // Once the OS has a decision (granted or denied), the only thing left
    // to do here is send the person to the system settings — an app can
    // neither re-show that dialog nor flip the switch itself.
    if (notifStatus === 'granted' || notifStatus === 'denied') {
      Linking.openSettings();
      return;
    }
    const token = await syncPushToken(s.serverUrl, s.token);
    setNotifStatus(token ? 'granted' : 'denied');
  }

  async function onSignOut() {
    if (s.serverUrl && s.token) {
      await forgetPushToken(s.serverUrl, s.token);
      await auth.logout(s.serverUrl, s.token);
    }
    s.signOut();
    qc.clear();
  }

  return (
    <View style={{ flex: 1, backgroundColor: c.groupedBackground }}>
      {sheet ? (
        <Stack.Screen
          options={{
            headerTitle: t('settings.title'),
            headerLeft: () => null,
            headerRight: () => (
              <Tap onPress={() => router.back()} accessibilityLabel={t('settings.close')}>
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
            {t('settings.title')}
          </Text>
          <View style={{ flex: 1, alignItems: 'flex-end' }}>
            <Tap onPress={() => router.back()} accessibilityLabel={t('settings.close')}>
              <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="close" size={16} color={c.text} strokeWidth={2.4} />
              </Glass>
            </Tap>
          </View>
        </View>
      ) : null}

      <ScrollView contentContainerStyle={{ paddingBottom: insets.bottom + 32 }}>
        <SectionLabel>{t('settings.sectionAppearance')}</SectionLabel>
        <Segmented<Appearance>
          grouped
          label={t('settings.theme')}
          value={s.appearance}
          onChange={s.setAppearance}
          options={[
            { value: 'system', label: t('settings.themeSystem') },
            { value: 'light', label: t('settings.themeLight') },
            { value: 'dark', label: t('settings.themeDark') },
          ]}
          style={{ marginHorizontal: 16 }}
        />

        <SectionLabel>{t('settings.sectionLanguage')}</SectionLabel>
        <Segmented<LanguageSetting>
          grouped
          label={t('settings.language')}
          value={s.language}
          onChange={s.setLanguage}
          options={[
            { value: 'system', label: t('settings.languageSystem') },
            { value: 'ru', label: t('settings.languageRu') },
            { value: 'kk', label: t('settings.languageKk') },
            { value: 'en', label: t('settings.languageEn') },
          ]}
          style={{ marginHorizontal: 16 }}
        />

        <SectionLabel>{t('settings.sectionServer')}</SectionLabel>
        {connected ? (
          <Group>
            <Row title={t('settings.connected')} detail={s.serverUrl.replace(/^https?:\/\//, '')} />
            <Tap scaleTo={1} onPress={onSignOut} accessibilityLabel={t('settings.signOut')}>
              <View style={{ minHeight: 46, paddingHorizontal: 16, justifyContent: 'center' }}>
                <Text tone="danger">{t('settings.signOut')}</Text>
              </View>
            </Tap>
          </Group>
        ) : (
          <Link href="/sign-in" asChild>
            <Link.AppleZoom>
              <Tap scaleTo={1} accessibilityLabel={t('settings.signInA11y')}>
                <Group>
                  <Row title={t('settings.signInTitle')} detail={t('settings.demo')} right={<Icon name="chevron" size={14} color={c.textMuted} strokeWidth={2.2} />} last />
                </Group>
              </Tap>
            </Link.AppleZoom>
          </Link>
        )}

        {connected && supportsPush() ? (
          <>
            <SectionLabel>{t('settings.sectionNotifications')}</SectionLabel>
            <Tap scaleTo={1} onPress={onNotificationsPress} accessibilityLabel={t('settings.notificationsEnableA11y')}>
              <Group>
                <Row
                  title={t('settings.notifications')}
                  detail={notifStatus === 'granted' ? t('settings.notificationsOn') : t('settings.notificationsOff')}
                  right={<Icon name="chevron" size={14} color={c.textMuted} strokeWidth={2.2} />}
                  last
                />
              </Group>
            </Tap>
          </>
        ) : null}

        <SectionLabel>{t('settings.sectionAbout')}</SectionLabel>
        <Group>
          <Row title={t('settings.mode')} detail={connected ? t('settings.modeServer') : t('settings.demo')} />
          <Row title={t('settings.version')} detail={Constants.expoConfig?.version ?? '—'} last />
        </Group>
      </ScrollView>
    </View>
  );
}
