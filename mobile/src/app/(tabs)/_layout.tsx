import { NativeTabs } from 'expo-router/native-tabs';

import { useT } from '@/i18n';
import { useIsDark } from '@/theme/use-theme';

// System tab bar: Liquid Glass on iOS 26, Material on Android. Icon-only —
// no blue tint, just black ink (white in dark mode), outline vs filled icon
// tells selected from unselected.
export default function TabsLayout() {
  const dark = useIsDark();
  const t = useT();
  const ink = dark ? '#FFFFFF' : '#111114';
  return (
    <NativeTabs iconColor={ink} minimizeBehavior="onScrollDown">
      <NativeTabs.Trigger name="index" accessibilityLabel={t('tabs.chats')}>
        <NativeTabs.Trigger.Label hidden>{t('tabs.chats')}</NativeTabs.Trigger.Label>
        <NativeTabs.Trigger.Icon sf={{ default: 'message', selected: 'message.fill' }} md={{ default: 'chat_bubble_outline', selected: 'chat_bubble' }} />
      </NativeTabs.Trigger>
      <NativeTabs.Trigger name="heroes" accessibilityLabel={t('tabs.heroes')}>
        <NativeTabs.Trigger.Label hidden>{t('tabs.heroes')}</NativeTabs.Trigger.Label>
        <NativeTabs.Trigger.Icon sf={{ default: 'star', selected: 'star.fill' }} md={{ default: 'star_border', selected: 'star' }} />
      </NativeTabs.Trigger>
      <NativeTabs.Trigger name="skills" accessibilityLabel={t('tabs.skills')}>
        <NativeTabs.Trigger.Label hidden>{t('tabs.skills')}</NativeTabs.Trigger.Label>
        <NativeTabs.Trigger.Icon sf={{ default: 'square.grid.2x2', selected: 'square.grid.2x2.fill' }} md="apps" />
      </NativeTabs.Trigger>
    </NativeTabs>
  );
}
