import { Link } from 'expo-router';
import { useMemo, useState } from 'react';
import { RefreshControl, ScrollView, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useHeroes } from '@/api/queries';
import type { Hero } from '@/api/types';
import { ErrorState, Loading } from '@/components/states';
import { Avatar } from '@/components/ui/avatar';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { Segmented } from '@/components/ui/segmented';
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

  return (
    <ScrollView
      style={{ backgroundColor: c.background }}
      contentContainerStyle={{ paddingTop: topInsetFor(insets.top) + 8, paddingBottom: tabBarSpace + 16 }}
      contentInsetAdjustmentBehavior="automatic"
      refreshControl={<RefreshControl refreshing={refreshing} onRefresh={onRefresh} tintColor={c.textSecondary} />}>
      <View style={{ flexDirection: 'row', justifyContent: 'flex-end', paddingHorizontal: 16 }}>
        <Link href="/hero/new" asChild>
          <Link.AppleZoom>
            <Tap accessibilityLabel="Создать героя">
              <Glass interactive style={{ height: 44, paddingHorizontal: 18, borderRadius: 22, justifyContent: 'center' }}>
                <Text>Создать</Text>
              </Glass>
            </Tap>
          </Link.AppleZoom>
        </Link>
      </View>
      <Text variant="largeTitle" accessibilityRole="header" style={{ paddingHorizontal: 16, paddingBottom: 4 }}>
        Герои
      </Text>
      <Text variant="callout" tone="secondary" style={{ paddingHorizontal: 16, paddingBottom: 14 }}>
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
        style={{ marginHorizontal: 16, marginBottom: 14 }}
      />

      {isLoading ? (
        <Loading />
      ) : error ? (
        <ErrorState message={error.message} onRetry={refetch} />
      ) : (
        <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10, paddingHorizontal: 16 }}>
          {heroes.map((h) => (
            <HeroCard key={h.id} hero={h} />
          ))}
          <View style={{ width: '100%' }}>
            <Link href="/hero/new" asChild>
              <Link.AppleZoom>
                <Tap
                  scaleTo={0.98}
                  accessibilityLabel="Создать своего героя"
                  style={{ borderWidth: 1.5, borderStyle: 'dashed', borderColor: c.dashed, borderRadius: radius.card, padding: 14, flexDirection: 'row', alignItems: 'center', gap: 12 }}>
                  <View style={{ width: 44, height: 44, borderRadius: 22, backgroundColor: c.fill, alignItems: 'center', justifyContent: 'center' }}>
                    <Icon name="plus" size={20} color={c.accent} strokeWidth={2.2} />
                  </View>
                  <View style={{ flex: 1 }}>
                    <Text weight="semibold">Создать своего героя</Text>
                    <Text variant="footnote" tone="secondary">
                      Имя, характер, голос — за минуту
                    </Text>
                  </View>
                </Tap>
              </Link.AppleZoom>
            </Link>
          </View>
        </View>
      )}
    </ScrollView>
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
            style={{ borderWidth: 1, borderColor: c.separator, borderRadius: radius.card, padding: 14, gap: 8, backgroundColor: c.card, minHeight: 186 }}>
            <Avatar avatar={{ kind: 'hero', icon: hero.icon, color: hero.color }} size={56} />
            <Text weight="semibold" numberOfLines={1}>
              {hero.name}
            </Text>
            <Text variant="footnote" tone="secondary" numberOfLines={3}>
              {hero.bio}
            </Text>
            <View style={{ flexDirection: 'row', alignItems: 'center', gap: 5, marginTop: 'auto' }}>
              {hero.online ? <View style={{ width: 7, height: 7, borderRadius: 4, backgroundColor: c.success }} /> : null}
              <Text variant="caption" color={hero.online ? c.success : c.textSecondary}>
                {hero.status}
              </Text>
            </View>
          </Tap>
        </Link.AppleZoom>
      </Link>
    </View>
  );
}
