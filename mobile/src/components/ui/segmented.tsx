import { Platform, View, type ViewStyle } from 'react-native';

import { radius } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

import { Tap } from './pressable';
import { Text } from './text';

const activeShadow: ViewStyle =
  Platform.OS === 'android'
    ? { elevation: 1 }
    : { shadowColor: '#000', shadowOpacity: 0.08, shadowRadius: 2, shadowOffset: { width: 0, height: 1 } };

// Web fallback: a static highlighted pill, no mount/layout animation (nothing
// to jump on screen open). iOS/Android use the native control — see .native.tsx.
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  label,
  style,
  grouped,
}: {
  options: { value: T; label: string }[];
  value: T;
  onChange: (v: T) => void;
  label: string;
  style?: ViewStyle;
  grouped?: boolean;
}) {
  const c = useColors();
  return (
    <View
      accessibilityRole="radiogroup"
      accessibilityLabel={label}
      style={[{ flexDirection: 'row', backgroundColor: grouped ? c.segmentTrack : c.fill, borderRadius: radius.segment, padding: 2 }, style]}>
      {options.map((o) => {
        const on = o.value === value;
        return (
          <Tap
            key={o.value}
            accessibilityRole="radio"
            accessibilityState={{ selected: on }}
            haptic
            scaleTo={0.98}
            onPress={() => onChange(o.value)}
            style={{
              flex: 1, height: 32, borderRadius: 7, alignItems: 'center', justifyContent: 'center',
              backgroundColor: on ? c.card : 'transparent',
              ...(on ? activeShadow : null),
            }}>
            <Text variant="subhead" weight={on ? 'medium' : 'regular'} tone={on ? 'primary' : 'tertiary'}>
              {o.label}
            </Text>
          </Tap>
        );
      })}
    </View>
  );
}
