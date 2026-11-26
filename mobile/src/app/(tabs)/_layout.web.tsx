import { TabList, TabSlot, TabTrigger, Tabs, type TabTriggerSlotProps } from 'expo-router/ui';
import { Pressable } from 'react-native';

import { Glass } from '@/components/ui/glass';
import { Icon, type IconName } from '@/components/ui/icon';
import { useT } from '@/i18n';
import { useColors, useIsDark } from '@/theme/use-theme';

// Web has no system tab bar: draw the concept's floating glass bar.
export default function TabsLayoutWeb() {
  const t = useT();
  return (
    <Tabs>
      <TabSlot style={{ flex: 1 }} />
      <TabList asChild>
        <Glass style={{ position: 'absolute', left: 20, right: 20, bottom: 28, borderRadius: 34, padding: 5, flexDirection: 'row' }}>
          <TabTrigger name="index" href="/" asChild>
            <TabButton icon="chat" label={t('tabs.chats')} />
          </TabTrigger>
          <TabTrigger name="heroes" href="/heroes" asChild>
            <TabButton icon="star" label={t('tabs.heroes')} />
          </TabTrigger>
          <TabTrigger name="skills" href="/skills" asChild>
            <TabButton icon="grid" label={t('tabs.skills')} />
          </TabTrigger>
        </Glass>
      </TabList>
    </Tabs>
  );
}

function TabButton({ icon, label, isFocused, ref, ...props }: TabTriggerSlotProps & { icon: IconName; label: string; ref?: React.Ref<never> }) {
  const c = useColors();
  const dark = useIsDark();
  // Icon-only, same as the native tab bar — no blue tint, outline vs filled tells selected apart.
  const ink = dark ? '#FFFFFF' : '#111114';
  return (
    <Pressable
      ref={ref as never}
      {...props}
      accessibilityLabel={label}
      style={{ flex: 1, minHeight: 54, alignItems: 'center', justifyContent: 'center', borderRadius: 28, backgroundColor: isFocused ? c.pressed : 'transparent' }}>
      <Icon name={icon} size={24} color={ink} fill={isFocused && icon !== 'grid'} />
    </Pressable>
  );
}
