import { View } from 'react-native';

import { useT } from '@/i18n';
import { useColors } from '@/theme/use-theme';

import { ZizMark } from './icon';
import { Text } from './text';

// Every AI participant carries a mark, so people always know who is human.
export function AIBadge({ size = 'sm', inverse }: { size?: 'xs' | 'sm' | 'md'; inverse?: string }) {
  const c = useColors();
  const t = useT();
  const bg = inverse ?? c.aiBadge;
  const fg = inverse ? '#111114' : c.aiBadgeText;
  const font = { xs: 9, sm: 10, md: 11 }[size];
  return (
    <View
      accessibilityLabel={t('common.ai')}
      style={{ backgroundColor: bg, borderRadius: size === 'xs' ? 4 : 5, paddingHorizontal: size === 'xs' ? 4 : 5, paddingVertical: 1 }}>
      <Text weight="semibold" color={fg} style={{ fontSize: font, lineHeight: font + 4 }}>
        {t('common.ai')}
      </Text>
    </View>
  );
}

// Pixel square shown next to AI names in lists.
export function AIPixel() {
  const c = useColors();
  const t = useT();
  return (
    <View
      accessibilityLabel={t('common.ai')}
      style={{ width: 16, height: 16, borderRadius: 4, backgroundColor: c.aiBadge, alignItems: 'center', justifyContent: 'center' }}>
      <ZizMark size={10} fg={c.aiBadgeText} bg={c.aiBadge} />
    </View>
  );
}
