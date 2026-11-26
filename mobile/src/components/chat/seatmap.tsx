import { Link } from 'expo-router';
import { ScrollView, StyleSheet, View } from 'react-native';

import type { SeatmapRow, SeatStatus } from '@/api/types';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { t as translate, useLanguage, useT } from '@/i18n';
import type { Language } from '@/i18n';
import { heroColor, type ThemeColors } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

export function seatLook(status: SeatStatus, c: ThemeColors) {
  switch (status) {
    case 'free':
      return { bg: c.accentSoft, fg: c.accent };
    case 'other': {
      const mint = heroColor('mint');
      return { bg: mint.bg, fg: mint.ink };
    }
    case 'taken':
      // Taken must read as "no" at a glance, not as a third, equally
      // tappable-looking colour next to free/other — people couldn't tell
      // occupied from just-a-different-price-zone when this was a muted grey.
      return { bg: c.dangerSoft, fg: c.danger };
  }
}

function statusLabel(status: SeatStatus, lang: Language): string {
  return { free: translate(lang, 'seatmap.free'), other: translate(lang, 'seatmap.otherTariff'), taken: translate(lang, 'seatmap.taken') }[status];
}

export function seatLabel(row: string, place: string, lang: Language) {
  return translate(lang, 'seatmap.rowPlace', row, place);
}

// SeatGrid illustrates a full kino.kz hall grid (movie_seats' deterministic
// "seatmap" message, see server/internal/app/kino_seatmap_mobile.go) — every
// seat, laid out by its real column (x — Place parsed as a number, which is
// what actually carries the aisle gap, see the server's seatmapSeat doc
// comment), so aisles line up the way they do on the actual site instead of
// seats just flowing edge to edge. A free seat's tap sends the same kind of
// plain-text answer a 'choices' pill does — the agent picks the booking flow
// back up from there. `scrollable` is off inside the full-screen zoom view
// (app/seatmap/[id].tsx), which pans/zooms the whole grid itself instead.
export function SeatGrid({
  rows,
  cellSize = 24,
  gap = 4,
  scrollable = true,
  maxHeight,
  onChoice,
}: {
  rows: SeatmapRow[];
  cellSize?: number;
  gap?: number;
  scrollable?: boolean;
  // Caps the rows area at a fixed height with its own vertical scroll — the
  // in-chat card uses this so a big hall stays a normal-sized bubble instead
  // of growing tall enough to scroll up under the chat's floating header;
  // the full-screen zoom view leaves it unset and pans/zooms instead.
  maxHeight?: number;
  onChoice: (t: string) => void;
}) {
  const c = useColors();
  const t = useT();
  const lang = useLanguage();
  const xs = rows.flatMap((r) => r.seats.map((s) => s.x));
  const minX = Math.min(...xs, 0);
  const maxX = Math.max(...xs, 0);
  const columns = Array.from({ length: maxX - minX + 1 }, (_, i) => minX + i);

  const grid = (
    <View style={{ gap: gap + 2 }}>
      {rows.map((row) => {
        const byX = new Map(row.seats.map((s) => [s.x, s]));
        return (
          <View key={row.label} style={{ flexDirection: 'row', alignItems: 'center', gap }}>
            <Text variant="caption" tone="tertiary" style={{ width: cellSize - 4, textAlign: 'right', marginRight: 2 }}>
              {row.label}
            </Text>
            {columns.map((x) => {
              const seat = byX.get(x);
              if (!seat) return <View key={x} style={{ width: cellSize, height: cellSize }} />;
              const look = seatLook(seat.status, c);
              const label = seatLabel(row.label, seat.place, lang);
              const cell = (
                <View style={{ width: cellSize, height: cellSize, borderRadius: 6, backgroundColor: look.bg, alignItems: 'center', justifyContent: 'center' }}>
                  <Text variant="caption" color={look.fg} style={{ fontVariant: ['tabular-nums'] }} numberOfLines={1}>
                    {seat.place}
                  </Text>
                </View>
              );
              if (seat.status === 'taken') {
                return (
                  <View key={x} accessibilityLabel={t('seatmap.takenA11y', label)}>
                    {cell}
                  </View>
                );
              }
              return (
                <Tap key={x} haptic onPress={() => onChoice(label)} accessibilityLabel={t('seatmap.freeA11y', label)}>
                  {cell}
                </Tap>
              );
            })}
          </View>
        );
      })}
    </View>
  );

  const horizontal = scrollable ? (
    <ScrollView horizontal showsHorizontalScrollIndicator={false}>
      {grid}
    </ScrollView>
  ) : (
    grid
  );
  const body = maxHeight ? (
    <ScrollView style={{ maxHeight }} nestedScrollEnabled>
      {horizontal}
    </ScrollView>
  ) : (
    horizontal
  );

  const present = new Set(rows.flatMap((r) => r.seats.map((s) => s.status)));

  return (
    <View style={{ gap: 10 }}>
      {/* The leading spacer matches the row label column exactly (same width,
          margin and row gap) so the screen bar centers over the seat columns
          themselves, not over the whole card including that label gutter. */}
      <View style={{ flexDirection: 'row', alignItems: 'center', gap }}>
        <View style={{ width: cellSize - 4, marginRight: 2 }} />
        <View style={{ flex: 1, alignItems: 'center', gap: 4 }}>
          <View style={{ width: Math.min(columns.length * (cellSize + gap) * 0.7, cellSize * 10), height: 8, borderRadius: 4, backgroundColor: c.fill }} />
          <Text variant="caption" tone="tertiary">
            {t('seatmap.screen')}
          </Text>
        </View>
      </View>
      <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 12, justifyContent: 'center' }}>
        {(['free', 'other', 'taken'] as const)
          .filter((s) => present.has(s))
          .map((s) => {
            const look = seatLook(s, c);
            return (
              <View key={s} style={{ flexDirection: 'row', alignItems: 'center', gap: 5 }}>
                <View style={{ width: 12, height: 12, borderRadius: 3, backgroundColor: look.bg }} />
                <Text variant="caption" tone="secondary">
                  {statusLabel(s, lang)}
                </Text>
              </View>
            );
          })}
      </View>
      {body}
    </View>
  );
}

// SeatMapCard is the chat-bubble version: title, a button that pushes
// app/seatmap/[id].tsx for a bigger, pinch-zoomable view, and the grid
// height-capped (see SeatGrid's maxHeight) so a big hall stays a normal
// chat bubble instead of a bubble taller than the screen itself.
export function SeatMapCard({
  title,
  rows,
  onChoice,
  chatId,
  messageId,
}: {
  title: string;
  rows: SeatmapRow[] | undefined;
  onChoice: (t: string) => void;
  chatId: string;
  messageId: string;
}) {
  const c = useColors();
  const t = useT();
  // rows can be missing on a message journaled before this card existed, or
  // while an older server build hasn't round-tripped it yet — fall back to a
  // plain note instead of crashing the whole message list over one stale card.
  if (!rows || rows.length === 0) {
    return (
      <View
        style={{
          alignSelf: 'flex-start',
          maxWidth: '78%',
          borderWidth: StyleSheet.hairlineWidth,
          borderColor: c.border,
          borderRadius: 16,
          backgroundColor: c.card,
          padding: 12,
          marginTop: 2,
          marginBottom: 6,
        }}>
        <Text variant="subhead" tone="secondary">
          {t('seatmap.outdated')}
        </Text>
      </View>
    );
  }

  return (
    <View
      style={{
        alignSelf: 'flex-start',
        maxWidth: '92%',
        borderWidth: StyleSheet.hairlineWidth,
        borderColor: c.border,
        borderRadius: 18,
        backgroundColor: c.card,
        padding: 12,
        marginTop: 2,
        marginBottom: 6,
        gap: 10,
      }}>
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
        <Text variant="subhead" weight="semibold" numberOfLines={1} style={{ flex: 1 }}>
          {title}
        </Text>
        {/* A plain push, not Link.AppleZoom: the native iOS zoom transition
            presents its destination as a dismissible card (complete with a
            swipe-down grab handle) that fought this screen's own full-bleed
            layout — the previous screen's header bled through at the top and
            content got squeezed to the bottom. A normal push has none of that. */}
        <Link href={{ pathname: '/seatmap/[id]', params: { id: messageId, chatId } }} asChild>
          <Tap
            haptic
            accessibilityLabel={t('seatmap.openFullA11y')}
            style={{ width: 28, height: 28, borderRadius: 14, backgroundColor: c.fill, alignItems: 'center', justifyContent: 'center' }}>
            <Icon name="expand" size={14} color={c.textSecondary} strokeWidth={2.2} />
          </Tap>
        </Link>
      </View>
      <SeatGrid rows={rows} maxHeight={230} onChoice={onChoice} />
    </View>
  );
}
