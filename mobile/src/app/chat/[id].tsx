import { Link, router, useLocalSearchParams } from 'expo-router';
import { useEffect, useMemo, useRef, useState } from 'react';
import { FlatList, KeyboardAvoidingView, Platform, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useChat, useMarkRead, useMessages, useSendMessage, type PendingMessage } from '@/api/queries';
import type { Chat } from '@/api/types';
import { Composer, type Draft } from '@/components/chat/composer';
import { MessageRow } from '@/components/chat/message';
import { buildRows, type Row } from '@/components/chat/rows';
import { Typing } from '@/components/chat/typing';
import { ErrorState, Loading } from '@/components/states';
import { AIBadge } from '@/components/ui/ai-badge';
import { Avatar } from '@/components/ui/avatar';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useColors } from '@/theme/use-theme';

const HEADER = 96;

export default function ChatScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const c = useColors();
  const insets = useSafeAreaInsets();
  const chat = useChat(id);
  const messages = useMessages(id);
  const send = useSendMessage(id);
  const markRead = useMarkRead(id);
  // `seen` is only ever touched from inside renderItem (below), never from
  // this component's own render body, so marking a message "seen" is never a
  // render-body side effect — just ordinary bookkeeping for the next pass.
  const seen = useRef(new Set<string>());
  const [seededFor, setSeededFor] = useState<string | null>(null);
  const [headerHeight, setHeaderHeight] = useState(insets.top + HEADER);

  useEffect(() => {
    markRead.mutate();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  // Gate the very first render of a chat's messages so nothing animates in
  // on open — renderItem below still populates `seen` on that first pass, so
  // once this flips, the real freshness check already has every id it needs.
  if (messages.data && seededFor !== id) {
    setSeededFor(id);
  }

  const isGroup = chat.data?.kind === 'group';
  const rows = useMemo(() => buildRows((messages.data ?? []) as PendingMessage[], isGroup), [messages.data, isGroup]);
  const inverted = useMemo(() => [...rows].reverse(), [rows]);

  const lastText = send.variables?.text ?? '';
  const typingWho = send.isPending && chat.data ? replier(chat.data, lastText) : null;

  function onSend({ text, imageUri }: Draft) {
    send.mutate({ text, imageUri, tempId: `tmp-${Date.now()}` });
  }

  const renderItem = ({ item }: { item: Row }) => {
    if (item.kind === 'day') {
      return (
        <Text variant="caption" tone="secondary" style={{ textAlign: 'center', marginTop: 10, marginBottom: 8 }}>
          {item.label}
        </Text>
      );
    }
    const fresh = seededFor === id && !seen.current.has(item.message.id);
    seen.current.add(item.message.id);
    return (
      <MessageRow
        row={item}
        animate={fresh}
        onChoice={(t) => onSend({ text: t })}
        onRetry={(m) => m.type === 'text' && send.mutate({ text: m.text, tempId: `tmp-${Date.now()}` })}
      />
    );
  };

  const hero = chat.data?.kind === 'hero';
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
                  <Text variant="subhead">Позвонить: {chat.data.title}</Text>
                </Tap>
              </Link.AppleZoom>
            </Link>
          </View>
        ) : null}
        <Composer
          bottomInset={insets.bottom}
          onSend={onSend}
          placeholder={chat.data?.kind === 'ziz' ? 'Сообщение для Ziz' : isGroup ? '@Ziz или @герой — чтобы позвать ИИ' : 'Сообщение'}
        />
      </KeyboardAvoidingView>
      <Header chat={chat.data} top={insets.top} onHeight={setHeaderHeight} />
    </View>
  );
}

function replier(chat: Chat, text: string): string | null {
  if (chat.kind === 'person') return null;
  if (chat.kind === 'group') return /@\S/.test(text) ? (text.match(/@([\p{L}\d_]+)/u)?.[1] ?? 'Ziz') : null;
  return chat.title;
}

function Header({ chat, top, onHeight }: { chat?: Chat; top: number; onHeight: (h: number) => void }) {
  const c = useColors();
  const callable = chat && chat.kind !== 'person';
  return (
    <View
      style={{ position: 'absolute', top: 0, left: 0, right: 0, paddingTop: top + 8, paddingHorizontal: 14, flexDirection: 'row', alignItems: 'flex-start', justifyContent: 'space-between' }}
      pointerEvents="box-none"
      onLayout={(e) => onHeight(e.nativeEvent.layout.height)}>
      <Tap onPress={() => (router.canGoBack() ? router.back() : router.replace('/'))} accessibilityLabel="Назад к чатам">
        <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
          <Icon name="back" color={c.text} strokeWidth={2.2} />
        </Glass>
      </Tap>
      {chat ? (
        <Glass style={{ alignItems: 'center', gap: 3, paddingHorizontal: 14, paddingTop: 6, paddingBottom: 7, borderRadius: 26, maxWidth: 240 }}>
          <Link.AppleZoomTarget>
            <Avatar avatar={chat.avatar} size={chat.kind === 'group' ? 30 : 40} />
          </Link.AppleZoomTarget>
          <View style={{ flexDirection: 'row', alignItems: 'center', gap: 5 }}>
            <Text variant="caption" weight="medium" numberOfLines={1}>
              {chat.kind === 'group' && chat.subtitle ? `${chat.title} · ${chat.subtitle}` : chat.title}
            </Text>
            {chat.kind === 'hero' ? <AIBadge /> : null}
          </View>
        </Glass>
      ) : (
        <View />
      )}
      {callable ? (
        <Link href={`/call/${chat.id}`} asChild>
          <Link.AppleZoom>
            <Tap accessibilityLabel={`Позвонить: ${chat.title}`}>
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
