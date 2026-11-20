import { Link } from 'expo-router';
import { useMemo, useState } from 'react';
import { FlatList, RefreshControl, TextInput, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useChats } from '@/api/queries';
import type { Chat } from '@/api/types';
import { ErrorState, Loading } from '@/components/states';
import { AIPixel } from '@/components/ui/ai-badge';
import { Avatar, chatAvatar, GroupTile } from '@/components/ui/avatar';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { listStamp } from '@/lib/format';
import { tabBarSpace, topInsetFor } from '@/lib/layout';
import { useSettings } from '@/store/settings';
import { fonts } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

export default function ChatsScreen() {
  const c = useColors();
  const insets = useSafeAreaInsets();
  const { data, isLoading, error, refetch } = useChats();
  const demo = useSettings((s) => s.mode) === 'demo';
  const [query, setQuery] = useState('');
  // Not react-query's own isRefetching: sending a message or marking a chat
  // read invalidates this same query in the background, which would flip
  // isRefetching and pop the pull-to-refresh spinner open on return — only a
  // real pull should show it.
  const [refreshing, setRefreshing] = useState(false);
  async function onRefresh() {
    setRefreshing(true);
    try {
      await refetch();
    } finally {
      setRefreshing(false);
    }
  }

  const chats = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return data ?? [];
    return (data ?? []).filter((ch) => ch.title.toLowerCase().includes(q) || ch.lastMessage.toLowerCase().includes(q));
  }, [data, query]);
  const pinned = (data ?? []).filter((ch) => ch.pinned).slice(0, 4);

  const header = (
    <View style={{ paddingTop: topInsetFor(insets.top) + 8 }}>
      <View style={{ flexDirection: 'row', justifyContent: 'space-between', paddingHorizontal: 16 }}>
        <Link href="/settings" asChild>
          <Link.AppleZoom>
            <Tap accessibilityLabel="Настройки">
              <Glass style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }} interactive>
                <Icon name="settings" color={c.text} size={21} />
              </Glass>
            </Tap>
          </Link.AppleZoom>
        </Link>
        <Link href="/hero/new" asChild>
          <Link.AppleZoom>
            <Tap accessibilityLabel="Новый герой">
              <Glass style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }} interactive>
                <Icon name="compose" color={c.text} />
              </Glass>
            </Tap>
          </Link.AppleZoom>
        </Link>
      </View>
      <Text variant="largeTitle" style={{ paddingHorizontal: 16, paddingTop: 2, paddingBottom: 10 }} accessibilityRole="header">
        Чаты
      </Text>
      {demo ? (
        <Link href="/sign-in" asChild>
          <Link.AppleZoom>
            <Tap style={{ marginHorizontal: 16, marginBottom: 10, padding: 12, borderRadius: 12, backgroundColor: c.accentSoft }} accessibilityLabel="Подключить свой сервер Ziz">
              <Text variant="footnote" tone="accent" weight="medium">
                Демо-режим. Подключите свой сервер Ziz →
              </Text>
            </Tap>
          </Link.AppleZoom>
        </Link>
      ) : null}
      <View style={{ paddingHorizontal: 16, paddingBottom: 12 }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8, backgroundColor: c.fill, borderRadius: 11, paddingHorizontal: 10, height: 38 }}>
          <Icon name="search" size={16} color={c.textSecondary} strokeWidth={2} />
          <TextInput
            value={query}
            onChangeText={setQuery}
            placeholder="Поиск"
            placeholderTextColor={c.textSecondary}
            accessibilityLabel="Поиск по чатам"
            style={{ flex: 1, fontFamily: fonts.regular, fontSize: 16, color: c.text, paddingVertical: 0 }}
            clearButtonMode="while-editing"
          />
        </View>
      </View>
      {!query && pinned.length ? (
        <View style={{ flexDirection: 'row', paddingHorizontal: 12, paddingTop: 4, paddingBottom: 14, borderBottomWidth: 1, borderBottomColor: c.separator }}>
          {pinned.map((ch) => (
            <Link key={ch.id} href={`/chat/${ch.id}`} asChild>
              <Link.AppleZoom>
                <Tap style={{ flex: 1, alignItems: 'center', gap: 6 }} accessibilityLabel={ch.title}>
                  <View>
                    {ch.kind === 'group' ? <GroupTile title={ch.title} size={64} /> : <Avatar avatar={chatAvatar(ch)} size={64} />}
                    {ch.unread > 0 ? (
                      <View style={{ position: 'absolute', right: 0, top: 0, width: 14, height: 14, borderRadius: 7, backgroundColor: c.accent, borderWidth: 2, borderColor: c.background }} />
                    ) : null}
                  </View>
                  <Text variant="caption" numberOfLines={1} style={{ maxWidth: 80 }}>
                    {ch.title}
                  </Text>
                </Tap>
              </Link.AppleZoom>
            </Link>
          ))}
        </View>
      ) : null}
    </View>
  );

  // These two early returns skip the FlatList below, so unlike its
  // contentInsetAdjustmentBehavior="automatic" (which header's own
  // topInsetFor(insets.top) relies on and deliberately leaves at 0 on iOS),
  // nothing here pushes content below the notch/status bar — add the real
  // inset by hand instead.
  if (isLoading) return <View style={{ flex: 1, backgroundColor: c.background, paddingTop: insets.top }}>{header}<Loading /></View>;
  if (error) return <View style={{ flex: 1, backgroundColor: c.background, paddingTop: insets.top }}>{header}<ErrorState message={error.message} onRetry={refetch} /></View>;

  return (
    <FlatList
      style={{ backgroundColor: c.background }}
      data={chats}
      keyExtractor={(ch) => ch.id}
      ListHeaderComponent={header}
      renderItem={({ item }) => <ChatRow chat={item} />}
      ListEmptyComponent={
        <Text tone="secondary" style={{ textAlign: 'center', marginTop: 40 }}>
          {query ? 'Ничего не нашлось' : 'Пока нет чатов'}
        </Text>
      }
      contentContainerStyle={{ paddingBottom: tabBarSpace }}
      contentInsetAdjustmentBehavior="automatic"
      keyboardDismissMode="on-drag"
      refreshControl={<RefreshControl refreshing={refreshing} onRefresh={onRefresh} tintColor={c.textSecondary} />}
    />
  );
}

function ChatRow({ chat }: { chat: Chat }) {
  const c = useColors();
  return (
    <Link href={`/chat/${chat.id}`} asChild>
      <Link.AppleZoom>
        <Tap
          scaleTo={0.985}
          accessibilityLabel={`${chat.title}${chat.isAI ? ', ИИ' : ''}. ${chat.lastMessage}`}
          style={{ flexDirection: 'row', gap: 12, paddingHorizontal: 16, paddingVertical: 10, alignItems: 'center' }}>
          {chat.kind === 'group' ? <GroupTile title={chat.title} /> : <Avatar avatar={chatAvatar(chat)} />}
          <View style={{ flex: 1, minWidth: 0, borderBottomWidth: 1, borderBottomColor: c.separator, paddingBottom: 10 }}>
            <View style={{ flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
              <View style={{ flexDirection: 'row', alignItems: 'center', gap: 6, flexShrink: 1 }}>
                <Text weight="semibold" numberOfLines={1} style={{ flexShrink: 1 }}>
                  {chat.title}
                </Text>
                {chat.isAI && chat.kind !== 'ziz' ? <AIPixel /> : null}
              </View>
              <Text variant="subhead" tone={chat.unread ? 'accent' : 'secondary'}>
                {listStamp(chat.updatedAt)}
              </Text>
            </View>
            <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8, marginTop: 2 }}>
              <Text variant="callout" tone="secondary" numberOfLines={2} style={{ flex: 1 }}>
                {chat.lastMessage}
              </Text>
              {chat.unread > 0 ? (
                <View style={{ minWidth: 20, height: 20, borderRadius: 10, backgroundColor: c.accent, paddingHorizontal: 6, alignItems: 'center', justifyContent: 'center' }}>
                  <Text variant="caption" weight="semibold" tone="inverse">
                    {chat.unread}
                  </Text>
                </View>
              ) : null}
            </View>
          </View>
        </Tap>
      </Link.AppleZoom>
    </Link>
  );
}
