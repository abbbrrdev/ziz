import { SegmentedControl, type NativeSegmentedControlChangeEvent } from '@expo/ui/community/segmented-control';
import type { ViewStyle } from 'react-native';

import { useIsDark } from '@/theme/use-theme';

// iOS: SwiftUI segmented Picker (Liquid Glass on iOS 26). Android: Material 3
// SegmentedButton row. Both are native controls — no mount/layout animation to tame.
// No tintColor override: the default native style (light gray track, white
// selected pill on iOS — same as e.g. a navigation bar segmented control) is
// what we want, not a blue brand tint.
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  label,
  style,
}: {
  options: { value: T; label: string }[];
  value: T;
  onChange: (v: T) => void;
  label: string;
  style?: ViewStyle;
  grouped?: boolean;
}) {
  const dark = useIsDark();
  const selectedIndex = Math.max(0, options.findIndex((o) => o.value === value));

  return (
    <SegmentedControl
      values={options.map((o) => o.label)}
      selectedIndex={selectedIndex}
      onChange={(e: NativeSegmentedControlChangeEvent) => {
        const next = options[e.nativeEvent.selectedSegmentIndex];
        if (next) onChange(next.value);
      }}
      appearance={dark ? 'dark' : 'light'}
      accessibilityLabel={label}
      style={[{ height: 32 }, style]}
    />
  );
}
