import { Link, router } from 'expo-router';
import { useMemo, useState } from 'react';
import { Alert, RefreshControl, ScrollView, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useHeroActions, useHeroes } from '@/api/queries';
import { useApi } from '@/api';
import { useT } from '@/i18n';
import { AIBadge } from '@/components/ui/ai-badge';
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
  const t = useT();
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
            <Tap accessibilityLabel={t('hero.create')}>
              <Glass interactive style={{ height: 44, paddingHorizontal: 18, borderRadius: 22, justifyContent: 'center' }}>
                <Text>{t('hero.create')}</Text>
              </Glass>
            </Tap>
          </Link.AppleZoom>
        </Link>
      </View>
      <Text variant="largeTitle" accessibilityRole="header" style={{ paddingHorizontal: 16, paddingBottom: 4 }}>
        {t('hero.title')}
      </Text>
      <Text variant="callout" tone="secondary" style={{ paddingHorizontal: 16, paddingBottom: 14 }}>
        {t('hero.intro')}
      </Text>
      <Segmented
        label={t('hero.title')}
        value={tab}
        onChange={setTab}
        options={[
          { value: 'mine', label: t('hero.mine') },
          { value: 'popular', label: t('hero.popular') },
          { value: 'new', label: t('hero.new') },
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
                  accessibilityLabel={t('hero.create')}
                  style={{ borderWidth: 1.5, borderStyle: 'dashed', borderColor: c.dashed, borderRadius: radius.card, padding: 14, flexDirection: 'row', alignItems: 'center', gap: 12 }}>
                  <View style={{ width: 44, height: 44, borderRadius: 22, backgroundColor: c.fill, alignItems: 'center', justifyContent: 'center' }}>
                    <Icon name="plus" size={20} color={c.accent} strokeWidth={2.2} />
                  </View>
                  <View style={{ flex: 1 }}>
                    <Text weight="semibold">{t('hero.create')}</Text>
                    <Text variant="footnote" tone="secondary">
                      {t('hero.intro')}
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
  const t = useT();
  const actions = useHeroActions();
  const api = useApi();
  const status = api.isDemo ? hero.status : t('common.ai');
  function open() { actions.open.mutate(hero.id, { onSuccess: ({ chat }) => router.push(`/chat/${chat.id}`), onError: (e) => Alert.alert(t('hero.title'), e.message) }); }
  function remove() { Alert.alert(t('hero.deleteTitle'), t('hero.deleteBody'), [
    { text: t('hero.cancel'), style: 'cancel' },
    { text: t('hero.delete'), style: 'destructive', onPress: () => actions.remove.mutate(hero.id, { onError: (e) => Alert.alert(t('hero.title'), e.message) }) },
  ]); }
  return (
    <View style={{ width: '48.5%', flexGrow: 1, flexBasis: '45%' }}>

          <Tap onPress={open}
            scaleTo={0.97}
            accessibilityLabel={`${hero.name}. ${hero.bio}. ${status}`}
            style={{ borderWidth: 1, borderColor: c.separator, borderRadius: radius.card, padding: 14, gap: 8, backgroundColor: c.card, minHeight: 186 }}>
            <Avatar avatar={{ kind: 'hero', icon: hero.icon, color: hero.color }} size={56} />
            <AIBadge />
            <Text weight="semibold" numberOfLines={1}>
              {hero.name}
            </Text>
            <Text variant="footnote" tone="secondary" numberOfLines={3}>
              {hero.bio}
            </Text>
            <View style={{ flexDirection: 'row', alignItems: 'center', gap: 5, marginTop: 'auto' }}>
              {hero.online ? <View style={{ width: 7, height: 7, borderRadius: 4, backgroundColor: c.success }} /> : null}
              <Text variant="caption" color={hero.online ? c.success : c.textSecondary}>
                {status}
              </Text>
            </View>
          </Tap>
      {hero.mine ? <View style={{ flexDirection: 'row', justifyContent: 'space-around', padding: 8 }}>
        <Tap onPress={() => router.push({ pathname: '/hero/new', params: { id: hero.id } })}><Text color={c.accent}>{t('hero.edit')}</Text></Tap>
        <Tap onPress={remove}><Text tone="danger">{t('hero.delete')}</Text></Tap>
      </View> : null}
    </View>
  );
}
