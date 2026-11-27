import { Link, router, useLocalSearchParams } from 'expo-router';
import { useEffect, useMemo, useRef, useState } from 'react';
import { Alert, FlatList, KeyboardAvoidingView, Platform, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useChat, useClearMessages, useHeroes, useMarkRead, useMessages, useSendMessage, type PendingMessage } from '@/api/queries';
import type { Chat } from '@/api/types';
import { Composer, type Draft } from '@/components/chat/composer';
import { MessageRow } from '@/components/chat/message';
import { PickerCard } from '@/components/chat/picker';
import { buildRows, rowId, type Row } from '@/components/chat/rows';
import { Typing } from '@/components/chat/typing';
import { ErrorState, Loading } from '@/components/states';
import { AIBadge } from '@/components/ui/ai-badge';
import { Avatar, chatAvatar } from '@/components/ui/avatar';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useLanguage, useT } from '@/i18n';
import { useColors } from '@/theme/use-theme';

const HEADER = 96;

export default function ChatScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const c = useColors();
  const t = useT();
  const lang = useLanguage();
  const insets = useSafeAreaInsets();
  const chat = useChat(id);
  const heroes = useHeroes();
  const messages = useMessages(id);
  const send = useSendMessage(id);
  const markRead = useMarkRead(id);
  const clearMessages = useClearMessages(id);
  // `baseline` is the id snapshot taken the moment this chat's messages
  // first loaded — those ids (and only those) never animate in, no matter
  // how many times they re-render (open, or a poll refetching history).
  // `seen` is only ever touched from inside renderItem (below), never from
  // this component's own render body: it tracks which non-baseline ids have
  // already played their entering animation once, so a later re-render of
  // the same new message doesn't replay it.
  const seen = useRef(new Set<string>());
  const [baseline, setBaseline] = useState<{ id: string | null; ids: Set<string> }>({ id: null, ids: new Set() });
  const [headerHeight, setHeaderHeight] = useState(insets.top + HEADER);

  useEffect(() => {
    markRead.mutate();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  if (messages.data && baseline.id !== id) {
    setBaseline({ id, ids: new Set(messages.data.map(rowId)) });
  }

  const isGroup = chat.data?.kind === 'group';
  const rows = useMemo(() => buildRows((messages.data ?? []) as PendingMessage[], isGroup, lang), [messages.data, isGroup, lang]);
  const inverted = useMemo(() => [...rows].reverse(), [rows]);

  const lastText = send.variables?.text ?? '';
  // A picker mid-flow shows its own loading row in place of the step just
  // answered — the global "печатает" bubble would just duplicate it.
  const lastRowIsPendingPicker = inverted[0]?.kind === 'picker' && send.isPending;
  const typingWho = send.isPending && !lastRowIsPendingPicker && chat.data ? replier(chat.data, lastText) : null;

  function onSend({ text, imageUri }: Draft) {
    send.mutate({ text, imageUri, tempId: `tmp-${Date.now()}` });
  }

  function onClear() {
    Alert.alert(t('chat.clearTitle'), t('chat.clearBody'), [
      { text: t('chat.cancel'), style: 'cancel' },
      {
        text: t('chat.clear'),
        style: 'destructive',
        onPress: () => clearMessages.mutate(undefined, { onError: (e) => Alert.alert(t('chat.clearFailedTitle'), e.message) }),
      },
    ]);
  }

  const renderItem = ({ item, index }: { item: Row; index: number }) => {
    if (item.kind === 'day') {
      return (
        <Text variant="caption" tone="secondary" style={{ textAlign: 'center', marginTop: 10, marginBottom: 8 }}>
          {item.label}
        </Text>
      );
    }
    if (item.kind === 'picker') {
      return <PickerCard steps={item.steps} onChoice={(t) => onSend({ text: t })} pending={index === 0 && send.isPending} />;
    }
    const rid = rowId(item.message);
    const fresh = baseline.id === id && !baseline.ids.has(rid) && !seen.current.has(rid);
    seen.current.add(rid);
    return (
      <MessageRow
        row={item}
        animate={fresh}
        onChoice={(t) => onSend({ text: t })}
        onRetry={(m) => m.type === 'text' && send.mutate({ text: m.text, tempId: `tmp-${Date.now()}` })}
      />
    );
  };

  const hero = chat.data?.kind === 'hero' && heroes.data?.some((h) => h.id === chat.data?.heroId && h.canCall) === true;
  return (
    <View style={{ flex: 1, backgroundColor: c.background }}>
      <KeyboardAvoidingView style={{ flex: 1 }} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
        {messages.isLoading || chat.isLoading ? (
          <Loading />
        ) : messages.error || chat.error ? (
          <View style={{ flex: 1, paddingTop: headerHeight }}>
            <ErrorState message={(messages.error ?? chat.error)!.message} onRetry={() => { chat.refetch(); messages.refetch(); }} />
          </View>
        ) : (
          <FlatList
            inverted
            data={inverted}
            keyExtractor={(r) => r.key}
            renderItem={renderItem}
            ListHeaderComponent={typingWho ? <Typing who={isGroup ? typingWho : undefined} /> : undefined}
            contentContainerStyle={{ paddingHorizontal: 12, paddingTop: 8, paddingBottom: headerHeight + 8 }}
            keyboardDismissMode="interactive"
            keyboardShouldPersistTaps="handled"
          />
        )}
        {hero && chat.data ? (
          <View style={{ flexDirection: 'row', gap: 6, paddingHorizontal: 12 }}>
            <Link href={`/call/${chat.data.id}`} asChild>
              <Link.AppleZoom>
                <Tap style={{ height: 34, paddingHorizontal: 12, borderRadius: 17, borderWidth: 1, borderColor: c.border, backgroundColor: c.card, justifyContent: 'center' }}>
                  <Text variant="subhead">{t('hero.voiceTitle')}</Text>
                </Tap>
              </Link.AppleZoom>
            </Link>
          </View>
        ) : null}
        <Composer
          bottomInset={insets.bottom}
          onSend={onSend}
          placeholder={chat.data?.kind === 'ziz' ? t('chat.placeholderZiz') : isGroup ? t('chat.placeholderGroup') : t('chat.placeholderDefault')}
        />
      </KeyboardAvoidingView>
      <Header chat={chat.data} callable={hero} top={insets.top} onHeight={setHeaderHeight} onClear={chat.data?.kind === 'ziz' ? onClear : undefined} />
    </View>
  );
}

function replier(chat: Chat, text: string): string | null {
  if (chat.kind === 'person') return null;
  if (chat.kind === 'group') return /@\S/.test(text) ? (text.match(/@([\p{L}\d_]+)/u)?.[1] ?? 'Ziz') : null;
  return chat.title;
}

function Header({ chat, callable, top, onHeight, onClear }: { chat?: Chat; callable: boolean; top: number; onHeight: (h: number) => void; onClear?: () => void }) {
  const c = useColors();
  const t = useT();
  const pill = chat ? (
    <Glass style={{ alignItems: 'center', gap: 3, paddingHorizontal: 14, paddingTop: 6, paddingBottom: 7, borderRadius: 26, maxWidth: 240 }}>
      <Avatar avatar={chatAvatar(chat)} size={chat.kind === 'group' ? 30 : 40} />
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 5 }}>
        <Text variant="caption" weight="medium" numberOfLines={1}>
          {chat.kind === 'group' && chat.subtitle ? `${chat.title} · ${chat.subtitle}` : chat.title}
        </Text>
        {chat.kind === 'hero' ? <AIBadge /> : null}
      </View>
    </Glass>
  ) : null;
  return (
    <View
      style={{ position: 'absolute', top: 0, left: 0, right: 0, paddingTop: top + 8, paddingHorizontal: 14, flexDirection: 'row', alignItems: 'flex-start', justifyContent: 'space-between' }}
      pointerEvents="box-none"
      onLayout={(e) => onHeight(e.nativeEvent.layout.height)}>
      <Tap onPress={() => (router.canGoBack() ? router.back() : router.replace('/'))} accessibilityLabel={t('chat.backA11y')}>
        <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
          <Icon name="back" color={c.text} strokeWidth={2.2} />
        </Glass>
      </Tap>
      {pill ? (
        onClear ? (
          <Tap onPress={onClear} haptic accessibilityLabel={t('chat.clearA11y')}>
            {pill}
          </Tap>
        ) : (
          pill
        )
      ) : (
        <View />
      )}
      {callable && chat ? (
        <Link href={`/call/${chat.id}`} asChild>
          <Link.AppleZoom>
            <Tap accessibilityLabel={t('hero.voiceTitle')}>
              <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="phone" color={c.text} />
              </Glass>
            </Tap>
          </Link.AppleZoom>
        </Link>
      ) : (
        <View style={{ width: 44 }} />
      )}
    </View>
  );
}
