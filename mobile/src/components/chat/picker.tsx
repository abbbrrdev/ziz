import { ActivityIndicator, View } from 'react-native';

import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useColors } from '@/theme/use-theme';

import type { PickerStep } from './rows';

// One updating container for a multi-step choice flow (pick a movie, pick a
// time, pick a cinema — kino_sessions re-filtered round-trip) instead of a
// fresh bubble pair per step: answered steps collapse to one line each, and
// the open step is either the next set of pills or a loading row while the
// reply for the step just answered is in flight.
export function PickerCard({ steps, onChoice, pending }: { steps: PickerStep[]; onChoice: (text: string) => void; pending: boolean }) {
  const c = useColors();
  const closed = steps.filter((s) => s.answer !== undefined);
  const openStep = steps[steps.length - 1];
  const open = openStep.answer === undefined ? openStep : undefined;

  return (
    <View style={{ alignSelf: 'flex-start', maxWidth: '86%', borderWidth: 1, borderColor: c.separator, borderRadius: 18, marginTop: 2, marginBottom: 6, overflow: 'hidden' }}>
      {closed.map((s) => (
        <View key={s.key} style={{ flexDirection: 'row', alignItems: 'center', gap: 8, paddingHorizontal: 14, paddingVertical: 9, borderBottomWidth: 1, borderBottomColor: c.separator }}>
          <Icon name="check" size={14} color={c.accent} strokeWidth={2.4} />
          <Text variant="subhead" tone="secondary" style={{ flexShrink: 1 }} numberOfLines={1}>
            {s.answer}
          </Text>
        </View>
      ))}
      <View style={{ padding: 12 }}>
        {open ? (
          <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 6 }}>
            {open.question.options.map((o) => (
              <Tap key={o} haptic onPress={() => onChoice(o)} style={{ height: 34, paddingHorizontal: 14, borderRadius: 17, borderWidth: 1, borderColor: c.border, backgroundColor: c.card, justifyContent: 'center' }}>
                <Text variant="subhead">{o}</Text>
              </Tap>
            ))}
          </View>
        ) : (
          <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8, paddingVertical: 2 }}>
            <ActivityIndicator size="small" color={c.textTertiary} />
            <Text variant="subhead" tone="tertiary">
              {pending ? 'Думаю…' : 'Жду ответ'}
            </Text>
          </View>
        )}
      </View>
    </View>
  );
}
