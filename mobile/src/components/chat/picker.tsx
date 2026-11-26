import { useEffect, useRef } from 'react';
import { ActivityIndicator, LayoutAnimation, StyleSheet, View } from 'react-native';

import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { useColors } from '@/theme/use-theme';

import type { PickerStep } from './rows';

// One updating container for a multi-step choice flow (pick a movie, pick a
// time, pick a cinema — kino_sessions re-filtered round-trip) instead of a
// fresh bubble pair per step: answered steps collapse to one line each, and
// the open step is either the next set of options or a loading row while the
// reply for the step just answered is in flight.
//
// Options render in one of two shapes, picked from the data itself:
//  - short values (times, dates, prices) → a wrapping grid of compact tiles,
//    the way cinema apps show showtimes;
//  - anything longer (movie titles, cinema names) → a plain list with
//    hairline separators, so long titles get two full lines instead of
//    being clipped inside a pill.

const SHORT_OPTION = 12; // chars — "10:30", "Сб, 22 нояб", "2 500 ₸"
const H_PAD = 16;

export function PickerCard({ steps, onChoice, pending }: { steps: PickerStep[]; onChoice: (text: string) => void; pending: boolean }) {
  const c = useColors();
  const t = useT();
  const closed = steps.filter((s) => s.answer !== undefined);
  const openStep = steps[steps.length - 1];
  const open = openStep.answer === undefined ? openStep : undefined;
  const hasTrailing = !!open || pending;

  // Animate the card resizing when a step collapses or a new one opens,
  // so the answer visibly "folds up" instead of the card jumping.
  const sig = `${closed.length}:${open ? 'o' : ''}:${pending ? 'p' : ''}`;
  const prevSig = useRef(sig);
  useEffect(() => {
    if (prevSig.current !== sig) {
      LayoutAnimation.configureNext(LayoutAnimation.create(220, 'easeInEaseOut', 'opacity'));
      prevSig.current = sig;
    }
  }, [sig]);

  const options = open?.question.options ?? [];
  const compact = options.length > 0 && options.every((o) => o.label.length <= SHORT_OPTION);

  return (
    <View
      style={{
        alignSelf: 'flex-start',
        width: compact || !open ? undefined : '86%',
        maxWidth: '86%',
        minWidth: 200,
        marginTop: 2,
        marginBottom: 6,
        borderRadius: 20,
        borderWidth: StyleSheet.hairlineWidth,
        borderColor: c.border,
        backgroundColor: c.card,
        overflow: 'hidden',
      }}>
      {/* Answered steps — a quiet trail of what's already been picked. */}
      {closed.length > 0 && (
        <View style={{ paddingVertical: 6, borderBottomWidth: hasTrailing ? StyleSheet.hairlineWidth : 0, borderBottomColor: c.separator }}>
          {closed.map((s) => (
            <View key={s.key} style={{ flexDirection: 'row', alignItems: 'center', gap: 10, paddingHorizontal: H_PAD, paddingVertical: 5 }}>
              <Icon name="check" size={13} color={c.accent} strokeWidth={2.6} />
              <Text variant="subhead" tone="secondary" style={{ flexShrink: 1 }} numberOfLines={1}>
                {s.answer}
              </Text>
            </View>
          ))}
        </View>
      )}

      {open ? (
        compact ? (
          <View style={{ padding: 10, flexDirection: 'row', flexWrap: 'wrap', gap: 6 }}>
            {options.map((o, i) => (
              <Tap
                key={`${i}:${o.value}`}
                haptic
                onPress={() => onChoice(o.value)}
                style={{
                  minWidth: 72,
                  height: 38,
                  paddingHorizontal: 12,
                  borderRadius: 10,
                  borderWidth: StyleSheet.hairlineWidth,
                  borderColor: c.border,
                  alignItems: 'center',
                  justifyContent: 'center',
                }}>
                <Text variant="subhead" style={{ fontVariant: ['tabular-nums'] }}>
                  {o.label}
                </Text>
              </Tap>
            ))}
          </View>
        ) : (
          <View>
            {options.map((o, i) => (
              <Tap key={`${i}:${o.value}`} haptic onPress={() => onChoice(o.value)}>
                <View style={{ flexDirection: 'row', alignItems: 'center', minHeight: 46, paddingLeft: H_PAD, paddingRight: 12, paddingVertical: 10, gap: 8 }}>
                  <Text variant="subhead" style={{ flex: 1 }} numberOfLines={2}>
                    {o.label}
                  </Text>
                  <Icon name="chevron" size={16} color={c.textTertiary} strokeWidth={2} />
                </View>
                {i < options.length - 1 && (
                  // Inset separator, iOS-list style — starts under the text, not at the card edge.
                  <View style={{ height: StyleSheet.hairlineWidth, marginLeft: H_PAD, backgroundColor: c.separator }} />
                )}
              </Tap>
            ))}
          </View>
        )
      ) : pending ? (
        // Only while this step's reply is actually in flight — once it
        // arrives, the reply becomes its own message below and this row
        // must disappear instead of spinning forever.
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10, paddingHorizontal: H_PAD, paddingVertical: 13 }}>
          <ActivityIndicator size="small" color={c.textTertiary} />
          <Text variant="subhead" tone="tertiary">
            {t('picker.thinking')}
          </Text>
        </View>
      ) : null}
    </View>
  );
}