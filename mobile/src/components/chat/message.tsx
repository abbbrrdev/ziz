import { VoicePlayer } from './voice-player';
import * as WebBrowser from 'expo-web-browser';
import { Image } from 'expo-image';
import { View } from 'react-native';
import Animated, { Easing, withTiming, type EntryExitAnimationFunction } from 'react-native-reanimated';
import Svg, { Path, Rect } from 'react-native-svg';

import type { PendingMessage } from '@/api/queries';
import { AIBadge } from '@/components/ui/ai-badge';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { pluralVotes, useLanguage, useT } from '@/i18n';
import { duration } from '@/lib/format';
import { radius } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

import { SeatMapCard } from './seatmap';
import type { Row } from './rows';

type Props = {
  row: Extract<Row, { kind: 'msg' }>;
  onChoice: (text: string) => void;
  onRetry: (m: PendingMessage) => void;
  animate: boolean;
};

// A plain fade + settle, no spring — a new bubble should ease in once,
// never bounce vertically.
const BUBBLE_IN_MS = 200;
const bubbleEasing = Easing.out(Easing.quad);
const bubbleEnter: EntryExitAnimationFunction = () => {
  'worklet';
  return {
    initialValues: { opacity: 0, transform: [{ translateY: 10 }] },
    animations: {
      opacity: withTiming(1, { duration: BUBBLE_IN_MS, easing: bubbleEasing }),
      transform: [{ translateY: withTiming(0, { duration: BUBBLE_IN_MS, easing: bubbleEasing }) }],
    },
  };
};

export function MessageRow({ row, onChoice, onRetry, animate }: Props) {
  const { message: m, showName, tail, gapBefore } = row;
  const mine = m.author.isMe;
  return (
    <Animated.View entering={animate ? bubbleEnter : undefined} style={{ marginTop: gapBefore ? 8 : 0 }}>
      {showName ? <SenderName name={m.author.name} ai={m.author.isAI} /> : null}
      <Body m={m} mine={mine} tail={tail} onChoice={onChoice} onRetry={onRetry} />
    </Animated.View>
  );
}

function SenderName({ name, ai }: { name: string; ai: boolean }) {
  return (
    <View style={{ flexDirection: 'row', alignItems: 'center', gap: 5, marginLeft: 14, marginTop: 8, marginBottom: 3 }}>
      <Text variant="caption" tone="secondary">
        {name}
      </Text>
      {ai ? <AIBadge size="xs" /> : null}
    </View>
  );
}

function Body({ m, mine, tail, onChoice, onRetry }: { m: PendingMessage; mine: boolean; tail: boolean; onChoice: (t: string) => void; onRetry: (m: PendingMessage) => void }) {
  const c = useColors();
  const t = useT();
  const lang = useLanguage();
  switch (m.type) {
    case 'text':
    case 'image':
      return (
        <View style={{ alignSelf: mine ? 'flex-end' : 'flex-start', maxWidth: '78%', marginBottom: 4 }}>
          <Bubble mine={mine} tail={tail} tint={m.author.color}>
            {m.type === 'image' ? (
              <Tap onPress={() => WebBrowser.openBrowserAsync(m.uri)} accessibilityLabel={t('message.openImageA11y')} accessibilityHint={t('message.openImageHint')}>
                <Image source={{ uri: m.uri }} style={{ width: 220, height: 220, borderRadius: 14, marginHorizontal: -9, marginTop: -4, marginBottom: m.text ? 6 : -4 }} contentFit="cover" />
              </Tap>
            ) : null}
            {m.type === 'text' || m.text ? <RichText text={m.type === 'text' ? m.text : (m.text ?? '')} mine={mine} /> : null}
          </Bubble>
          {m.reaction === 'heart' ? (
            <View
              accessibilityLabel={t('message.heartReactionA11y')}
              style={{ position: 'absolute', [mine ? 'left' : 'right']: -14, top: -14, width: 26, height: 26, borderRadius: 13, backgroundColor: c.bubbleIn, borderWidth: 2, borderColor: c.background, alignItems: 'center', justifyContent: 'center' }}>
              <Svg width={13} height={13} viewBox="0 0 24 24">
                <Path d="M12 21s-8-5-8-11a4.5 4.5 0 018-2.8A4.5 4.5 0 0120 10c0 6-8 11-8 11z" fill="#E5484D" />
              </Svg>
            </View>
          ) : null}
          {m.failed ? (
            <Tap onPress={() => onRetry(m)} style={{ alignSelf: 'flex-end', marginTop: 4 }} accessibilityLabel={t('message.resendA11y')}>
              <Text variant="caption" tone="danger" weight="medium">
                {t('message.notSentResend')}
              </Text>
            </Tap>
          ) : null}
        </View>
      );
    case 'voice':
      if (m.uri) return <View style={{ alignSelf: mine ? 'flex-end' : 'flex-start', marginBottom: 4 }}><Bubble mine={mine} tail={tail}><VoicePlayer uri={m.uri} text={m.text} /></Bubble></View>;
      return (
        <View style={{ alignSelf: mine ? 'flex-end' : 'flex-start', marginBottom: 4 }}>
          <Bubble mine={mine} tail={tail}>
            <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10, width: 184, paddingVertical: 1 }}>
              <View style={{ width: 30, height: 30, borderRadius: 15, backgroundColor: mine ? '#FFFFFF' : c.text, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="play" size={12} color={mine ? c.accent : c.background} />
              </View>
              <Waveform color={mine ? '#FFFFFF' : c.textTertiary} />
              <Text variant="caption" color={mine ? '#FFFFFF' : c.textTertiary}>
                {duration(m.seconds)}
              </Text>
            </View>
          </Bubble>
        </View>
      );
    case 'event':
      return (
        <View style={{ alignSelf: 'center', flexDirection: 'row', alignItems: 'center', gap: 8, marginVertical: 10, paddingHorizontal: 12, paddingVertical: 6, borderWidth: 1, borderColor: c.separator, borderRadius: 14, maxWidth: '92%' }}>
          <Icon name={m.icon === 'call' ? 'phone' : 'bookmark'} size={14} color={c.textTertiary} strokeWidth={2} />
          <Text variant="footnote" tone="tertiary" style={{ flexShrink: 1 }}>
            {m.text}
          </Text>
          {m.action ? (
            <Text variant="footnote" tone="accent" weight="medium">
              {m.action}
            </Text>
          ) : null}
        </View>
      );
    case 'choices':
      return (
        <View style={{ alignSelf: 'flex-start', flexDirection: 'row', flexWrap: 'wrap', gap: 6, marginTop: 2, marginBottom: 6 }}>
          {m.options.map((o, i) => (
            <Tap key={`${i}:${o.value}`} haptic onPress={() => onChoice(o.value)} style={{ height: 34, paddingHorizontal: 14, borderRadius: 17, borderWidth: 1, borderColor: c.border, backgroundColor: c.card, justifyContent: 'center' }}>
              <Text variant="subhead">{o.label}</Text>
            </Tap>
          ))}
        </View>
      );
    case 'poll': {
      const total = m.options.reduce((s, o) => s + o.votes, 0) || 1;
      const max = Math.max(...m.options.map((o) => o.votes));
      return (
        <View style={{ alignSelf: 'flex-start', width: '78%', borderWidth: 1, borderColor: c.separator, borderRadius: 16, paddingHorizontal: 12, paddingVertical: 10, gap: 8, marginTop: 3, marginBottom: 4 }}>
          {m.options.map((o) => (
            <View key={o.label} style={{ gap: 6 }} accessibilityLabel={`${o.label}: ${o.votes}`}>
              <View style={{ flexDirection: 'row', justifyContent: 'space-between' }}>
                <Text variant="callout">{o.label}</Text>
                <Text variant="callout" tone="secondary">
                  {pluralVotes(lang, o.votes)}
                </Text>
              </View>
              <View style={{ height: 6, borderRadius: 3, backgroundColor: c.separator }}>
                <View style={{ width: `${(o.votes / total) * 100}%`, height: 6, borderRadius: 3, backgroundColor: o.votes === max ? c.accent : c.textMuted }} />
              </View>
            </View>
          ))}
        </View>
      );
    }
    case 'link':
      return (
        <Tap
          onPress={() => WebBrowser.openBrowserAsync(m.url)}
          // onPress={() => {
          //   WebBrowser.openBrowserAsync("https://quokka-nc65jw.my.canva.site/")
          // }}
          accessibilityRole="link"
          accessibilityLabel={`${m.title}, ${m.host}`}
          style={{ alignSelf: 'flex-start', width: 250, borderRadius: 18, overflow: 'hidden', borderWidth: 1, borderColor: c.separator, marginTop: 4, marginBottom: 4 }}>
          <View style={{ height: 86, backgroundColor: m.cover.bg, alignItems: 'center', justifyContent: 'center', gap: 6 }}>
            <Icon name={m.cover.kicker.includes('ФАЙЛ') ? 'doc' : 'link'} size={26} color={m.cover.fg} strokeWidth={1.8} />
            <Text variant="caption" color={m.cover.fg} weight="medium" style={{ letterSpacing: 1 }}>
              {m.cover.kicker}
            </Text>
          </View>
          <View style={{ paddingHorizontal: 12, paddingVertical: 9, backgroundColor: c.fill }}>
            <Text variant="subhead" weight="semibold" numberOfLines={1}>
              {m.title}
            </Text>
            <Text variant="footnote" tone="secondary" numberOfLines={1}>
              {m.host}
            </Text>
          </View>
        </Tap>
      );
    case 'seatmap':
      return <SeatMapCard title={m.title} rows={m.rows} onChoice={onChoice} chatId={m.chatId} messageId={m.id} />;
  }
}

function Bubble({ mine, tail, tint, children }: { mine: boolean; tail: boolean; tint?: string; children: React.ReactNode }) {
  const c = useColors();
  const r = radius.bubble;
  const t = tail ? radius.bubbleTail : r;
  return (
    <View
      style={{
        backgroundColor: mine ? c.bubbleOut : (tint ?? c.bubbleIn),
        paddingHorizontal: 13,
        paddingVertical: 8,
        borderTopLeftRadius: r,
        borderTopRightRadius: r,
        borderBottomLeftRadius: mine ? r : t,
        borderBottomRightRadius: mine ? t : r,
      }}>
      {children}
    </View>
  );
}

// Matches a markdown link, [label](url) — the server sends buy_url/ics_url/
// and similar links this way (see internal/agent/persona.go's "Ссылки"
// rule), relying on the channel's own renderer to turn it into a tappable
// link instead of raw brackets.
const MARKDOWN_LINK = /^\[([^[\]]+)\]\((https?:\/\/[^\s)]+)\)$/;

// Highlights @mentions and renders [label](url) links as tappable text —
// the two inline forms the server's plain-text replies actually use.
function RichText({ text, mine }: { text: string; mine: boolean }) {
  const c = useColors();
  const color = mine ? c.bubbleOutText : c.bubbleInText;
  const parts = text.split(/(\[[^[\]]+\]\(https?:\/\/[^\s)]+\)|@[\p{L}\d_]+)/u);
  return (
    <Text color={color} selectable>
      {parts.map((p, i) => {
        const link = p.match(MARKDOWN_LINK);
        if (link) {
          const [, label, url] = link;
          return (
            <Text key={i} color={color} weight="semibold" style={{ textDecorationLine: 'underline' }} onPress={() => WebBrowser.openBrowserAsync(url)}>
              {label}
            </Text>
          );
        }
        if (p.startsWith('@')) {
          return (
            <Text key={i} color={color} weight="semibold">
              {p}
            </Text>
          );
        }
        return p;
      })}
    </Text>
  );
}

const bars = [6, 12, 18, 8, 14, 4, 16, 10, 20, 8, 14, 6, 12, 18, 8, 14, 4, 12, 6];
function Waveform({ color }: { color: string }) {
  return (
    <Svg width={104} height={24} viewBox="0 0 114 24" accessibilityElementsHidden importantForAccessibility="no-hide-descendants">
      {bars.map((h, i) => (
        <Rect key={i} x={i * 6} y={(24 - h) / 2} width={3} height={h} rx={1.5} fill={color} opacity={i < 11 ? 1 : 0.5} />
      ))}
    </Svg>
  );
}
