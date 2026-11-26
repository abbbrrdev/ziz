import { ActivityIndicator, View } from 'react-native';

import { useT } from '@/i18n';
import { useColors } from '@/theme/use-theme';

import { Tap } from './ui/pressable';
import { Text } from './ui/text';

export function Loading() {
  const c = useColors();
  return (
    <View style={{ flex: 1, alignItems: 'center', justifyContent: 'center', padding: 32 }}>
      <ActivityIndicator color={c.textSecondary} />
    </View>
  );
}

export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  const c = useColors();
  const t = useT();
  return (
    <View style={{ flex: 1, alignItems: 'center', justifyContent: 'center', padding: 32, gap: 12 }}>
      <Text variant="headline" style={{ textAlign: 'center' }}>
        {t('states.loadFailed')}
      </Text>
      <Text tone="secondary" style={{ textAlign: 'center' }}>
        {message}
      </Text>
      {onRetry ? (
        <Tap onPress={onRetry} style={{ marginTop: 4, height: 40, paddingHorizontal: 18, borderRadius: 20, backgroundColor: c.accentSoft, justifyContent: 'center' }}>
          <Text weight="semibold" tone="accent">
            {t('states.retry')}
          </Text>
        </Tap>
      ) : null}
    </View>
  );
}
