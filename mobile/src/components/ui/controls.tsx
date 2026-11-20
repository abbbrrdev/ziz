import { Switch, View } from 'react-native';

import { radius } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

import { Icon } from './icon';
import { Tap } from './pressable';
import { Text } from './text';

export function Chip({ label, selected, onPress }: { label: string; selected?: boolean; onPress?: () => void }) {
  const c = useColors();
  return (
    <Tap
      haptic
      accessibilityState={{ selected }}
      onPress={onPress}
      style={{
        height: 34, paddingHorizontal: 14, borderRadius: 17, justifyContent: 'center',
        backgroundColor: selected ? c.text : c.card,
        borderWidth: selected ? 0 : 1, borderColor: c.border,
      }}>
      <Text variant="subhead" color={selected ? c.background : c.text}>
        {label}
      </Text>
    </Tap>
  );
}

export function Toggle({ value, onValueChange, label }: { value: boolean; onValueChange: (v: boolean) => void; label: string }) {
  const c = useColors();
  return (
    // No thumbColor/ios_backgroundColor overrides: setting those on iOS drops the
    // native rendering and draws a custom thumb (the big white "donut" bug).
    <Switch accessibilityLabel={label} value={value} onValueChange={onValueChange} trackColor={{ true: c.success, false: c.segmentTrack }} />
  );
}

export function SectionLabel({ children }: { children: string }) {
  return (
    <Text variant="footnote" tone="secondary" style={{ marginTop: 18, marginBottom: 6, marginHorizontal: 32 }}>
      {children}
    </Text>
  );
}

export function Group({ children }: { children: React.ReactNode }) {
  const c = useColors();
  return <View style={{ marginHorizontal: 16, backgroundColor: c.card, borderRadius: radius.group, overflow: 'hidden' }}>{children}</View>;
}

export function Row({
  title,
  detail,
  onPress,
  right,
  last,
}: {
  title: string;
  detail?: string;
  onPress?: () => void;
  right?: React.ReactNode;
  last?: boolean;
}) {
  const c = useColors();
  const content = (
    <View
      style={{
        minHeight: 46, paddingHorizontal: 16, flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', gap: 12,
        borderBottomWidth: last ? 0 : 1, borderBottomColor: c.separator,
      }}>
      <Text>{title}</Text>
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 6, flexShrink: 1 }}>
        {detail ? (
          <Text tone="secondary" numberOfLines={1} style={{ flexShrink: 1 }}>
            {detail}
          </Text>
        ) : null}
        {right}
        {onPress && !right ? <Icon name="chevron" size={14} color={c.textMuted} strokeWidth={2.2} /> : null}
      </View>
    </View>
  );
  return onPress ? (
    <Tap scaleTo={1} onPress={onPress} accessibilityLabel={detail ? `${title}: ${detail}` : title}>
      {content}
    </Tap>
  ) : (
    content
  );
}
