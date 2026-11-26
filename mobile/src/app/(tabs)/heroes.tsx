import { Link } from 'expo-router';
import { useMemo, useState } from 'react';
import { RefreshControl, ScrollView, StyleSheet, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useHeroes } from '@/api/queries';
import type { Hero } from '@/api/types';
import { ErrorState, Loading } from '@/components/states';
import { Avatar } from '@/components/ui/avatar';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Segmented } from '@/components/ui/segmented';
import { Text } from '@/components/ui/text';
import { tabBarSpace, topInsetFor } from '@/lib/layout';
import { radius } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

type Tab = 'mine' | 'popular' | 'new';

export default function HeroesScreen() {
  const c = useColors();
  const insets = useSafeAreaInsets();
  const { data, isLoading, error, refetch } = useHeroes();
  const [tab, setTab] = useState<Tab>('mine');
  // Not react-query's own isRefetching: creating a hero invalidates this same
  // query in the background, which would flip isRefetching and pop the
  // pull-to-refresh spinner open on return — only a real pull should show it.
  const [refreshing, setRefreshing] = useState(false);
  async function onRefresh() {
    setRefreshing(true);
    try {
      await refetch();
    } finally {
      setRefreshing(false);
    }
  }

  const heroes = useMemo(() => {
    const all = data ?? [];
    if (tab === 'mine') return all.filter((h) => h.mine);
    if (tab === 'popular') return all.filter((h) => h.popular);
    return [...all].sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  }, [data, tab]);

  // A few faces for the empty "Мои" state, so it shows who you could talk to
  // instead of an empty dashed box.
  const preview = useMemo(() => (data ?? []).filter((h) => h.popular).slice(0, 3), [data]);

  return (
    <ScrollView
      style={{ backgroundColor: c.background }}
      contentContainerStyle={{ paddingTop: topInsetFor(insets.top) + 8, paddingBottom: tabBarSpace + 16 }}
      contentInsetAdjustmentBehavior="automatic"
      refreshControl={<RefreshControl refreshing={refreshing} onRefresh={onRefresh} tintColor={c.textSecondary} />}>
      {/* Title and the create action share one row — one entry point, not two. */}
      <View style={{ flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', paddingHorizontal: 16, paddingBottom: 4 }}>
        <Text variant="largeTitle" accessibilityRole="header">
          Герои
        </Text>
        <Link href="/hero/new" asChild>
          <Link.AppleZoom>
            <Tap accessibilityLabel="Создать героя">
              <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="plus" size={20} color={c.accent} strokeWidth={2.2} />
              </Glass>
            </Tap>
          </Link.AppleZoom>
        </Link>
      </View>
      <Text variant="callout" tone="secondary" style={{ paddingHorizontal: 16, paddingBottom: 16 }}>
        Друзья со своим характером. Пишут первыми, помнят, о чём вы говорили, и берут трубку.
      </Text>
      <Segmented
        label="Какие герои"
        value={tab}
        onChange={setTab}
        options={[
          { value: 'mine', label: 'Мои' },
          { value: 'popular', label: 'Популярные' },
          { value: 'new', label: 'Новые' },
        ]}
        style={{ marginHorizontal: 16, marginBottom: 16 }}
      />

      {isLoading ? (
        <Loading />
      ) : error ? (
        <ErrorState message={error.message} onRetry={refetch} />
      ) : heroes.length === 0 && tab === 'mine' ? (
        <EmptyMine preview={preview} onBrowse={() => setTab('popular')} />
      ) : heroes.length === 0 ? (
        <Text variant="callout" tone="secondary" style={{ textAlign: 'center', paddingTop: 48 }}>
          Здесь пока никого
        </Text>
      ) : (
        <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10, paddingHorizontal: 16 }}>
          {heroes.map((h) => (
            <HeroCard key={h.id} hero={h} />
          ))}
          {tab === 'mine' && <CreateRow />}
        </View>
      )}
    </ScrollView>
  );
}

function EmptyMine({ preview, onBrowse }: { preview: Hero[]; onBrowse: () => void }) {
  const c = useColors();
  return (
    <View style={{ alignItems: 'center', paddingHorizontal: 32, paddingTop: 40 }}>
      {preview.length > 0 ? (
        <View style={{ flexDirection: 'row', marginBottom: 20 }}>
          {preview.map((h, i) => (
            <View
              key={h.id}
              style={{
                marginLeft: i === 0 ? 0 : -16,
                borderRadius: 34,
                borderWidth: 3,
                borderColor: c.background,
                // middle face sits on top, so the trio reads as a group
                zIndex: i === 1 ? 2 : 1,
                transform: [{ translateY: i === 1 ? -6 : 0 }],
              }}>
              <Avatar avatar={{ kind: 'hero', icon: h.icon, color: h.color }} size={62} />
            </View>
          ))}
        </View>
      ) : (
        <View style={{ width: 72, height: 72, borderRadius: 36, backgroundColor: c.fill, alignItems: 'center', justifyContent: 'center', marginBottom: 20 }}>
          <Icon name="star" size={28} color={c.textSecondary} />
        </View>
      )}

      <Text variant="title" weight="semibold" style={{ textAlign: 'center', marginBottom: 6 }}>
        Своих героев пока нет
      </Text>
      <Text variant="callout" tone="secondary" style={{ textAlign: 'center', marginBottom: 24 }}>
        Придумайте друга с нужным характером и голосом — или начните с уже готовых.
      </Text>

      <Link href="/hero/new" asChild>
        <Link.AppleZoom>
          <Tap
            haptic
            scaleTo={0.97}
            accessibilityLabel="Создать героя"
            style={{ height: 50, paddingHorizontal: 28, borderRadius: 25, backgroundColor: c.accent, flexDirection: 'row', alignItems: 'center', gap: 8 }}>
            <Icon name="plus" size={18} color="#fff" strokeWidth={2.4} />
            <Text weight="semibold" color="#fff">
              Создать героя
            </Text>
          </Tap>
        </Link.AppleZoom>
      </Link>

      <Tap onPress={onBrowse} accessibilityLabel="Посмотреть популярных героев" style={{ paddingVertical: 14, paddingHorizontal: 12 }}>
        <Text weight="semibold" color={c.accent}>
          Посмотреть популярных
        </Text>
      </Tap>
    </View>
  );
}

// Quiet trailing row at the end of "Мои" once there's at least one hero.
function CreateRow() {
  const c = useColors();
  return (
    <View style={{ width: '100%' }}>
      <Link href="/hero/new" asChild>
        <Link.AppleZoom>
          <Tap
            scaleTo={0.98}
            accessibilityLabel="Создать своего героя"
            style={{ borderRadius: radius.card, paddingVertical: 14, paddingHorizontal: 14, flexDirection: 'row', alignItems: 'center', gap: 12, backgroundColor: c.fill }}>
            <View style={{ width: 36, height: 36, borderRadius: 18, backgroundColor: c.background, alignItems: 'center', justifyContent: 'center' }}>
              <Icon name="plus" size={18} color={c.accent} strokeWidth={2.2} />
            </View>
            <View style={{ flex: 1 }}>
              <Text weight="semibold">Ещё один герой</Text>
              <Text variant="footnote" tone="secondary">
                Имя, характер, голос — за минуту
              </Text>
            </View>
          </Tap>
        </Link.AppleZoom>
      </Link>
    </View>
  );
}

function HeroCard({ hero }: { hero: Hero }) {
  const c = useColors();
  return (
    <View style={{ width: '48.5%', flexGrow: 1, flexBasis: '45%' }}>
      <Link href={`/chat/hero-${hero.id}`} asChild>
        <Link.AppleZoom>
          <Tap
            scaleTo={0.97}
            accessibilityLabel={`${hero.name}. ${hero.bio}. ${hero.status}`}
            style={{
              borderWidth: StyleSheet.hairlineWidth,
              borderColor: c.separator,
              borderRadius: radius.card,
              padding: 14,
              gap: 6,
              backgroundColor: c.card,
              minHeight: 186,
            }}>
            <View style={{ marginBottom: 4 }}>
              <Avatar avatar={{ kind: 'hero', icon: hero.icon, color: hero.color }} size={52} />
              {hero.online ? (
                // Presence dot on the avatar, like in messengers — frees the bottom line for the status text.
                <View
                  style={{
                    position: 'absolute',
                    left: 40,
                    top: 40,
                    width: 14,
                    height: 14,
                    borderRadius: 7,
                    backgroundColor: c.success,
                    borderWidth: 2.5,
                    borderColor: c.card,
                  }}
                />
              ) : null}
            </View>
            <Text weight="semibold" numberOfLines={1}>
              {hero.name}
            </Text>
            <Text variant="footnote" tone="secondary" numberOfLines={3}>
              {hero.bio}
            </Text>
            <Text variant="caption" color={hero.online ? c.success : c.textSecondary} numberOfLines={1} style={{ marginTop: 'auto', paddingTop: 6 }}>
              {hero.status}
            </Text>
          </Tap>
        </Link.AppleZoom>
      </Link>
    </View>
  );
}