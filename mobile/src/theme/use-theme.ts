import { useColorScheme } from 'react-native';

import { useSettings } from '@/store/settings';

import { themes, type ThemeColors } from './tokens';

export function useColors(): ThemeColors {
  const system = useColorScheme();
  const appearance = useSettings((s) => s.appearance);
  const scheme = appearance === 'system' ? (system ?? 'light') : appearance;
  return scheme === 'dark' ? themes.dark : themes.light;
}

export function useIsDark(): boolean {
  const system = useColorScheme();
  const appearance = useSettings((s) => s.appearance);
  const scheme = appearance === 'system' ? (system ?? 'light') : appearance;
  return scheme === 'dark';
}
