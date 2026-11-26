import { useFocusEffect } from 'expo-router';
import { useCallback, useRef, useState } from 'react';
import { RefreshControl, ScrollView, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useSkills, useToggleSkill } from '@/api/queries';
import type { Skill } from '@/api/types';
import { ErrorState, Loading } from '@/components/states';
import { Toggle } from '@/components/ui/controls';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useT, type TranslationKey } from '@/i18n';
import { tabBarSpace, topInsetFor } from '@/lib/layout';
import { personTints, radius } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

const sectionTitleKeys: { id: Skill['section']; key: TranslationKey }[] = [
  { id: 'enabled', key: 'skills.enabled' },
  { id: 'catalog', key: 'skills.catalog' },
  { id: 'community', key: 'skills.community' },
];

export default function SkillsScreen() {
  const c = useColors();
  const t = useT();
  const sections = sectionTitleKeys.map((s) => ({ id: s.id, title: t(s.key) }));
  const insets = useSafeAreaInsets();
  const { data, isLoading, error, refetch } = useSkills();
  const toggle = useToggleSkill();
  const [refreshing, setRefreshing] = useState(false);

  // Which section a skill sits in is frozen to this snapshot, so toggling
  // one doesn't reshuffle the list under the user's finger — only a fresh
  // screen open or pull-to-refresh re-sorts. Each row still reads its own
  // enabled state live, off `data`, so the "Добавить" button swaps to a
  // toggle in place immediately.
  const [snapshot, setSnapshot] = useState<Skill[] | null>(null);
  const hadFocus = useRef(false);

  useFocusEffect(
    useCallback(() => {
      if (hadFocus.current && data) setSnapshot(data);
      hadFocus.current = true;
      // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []),
  );

  if (data && !snapshot) setSnapshot(data);

  // Not bound to react-query's own `isRefetching`: toggling a skill
  // invalidates this same query in the background, which would otherwise
  // flip `isRefetching` and pop the pull-to-refresh spinner open — the
  // "screen jumps when I press Добавить" bug. Only a real pull should show it.
  async function onRefresh() {
    setRefreshing(true);
    try {
      const res = await refetch();
      if (res.data) setSnapshot(res.data);
    } finally {
      setRefreshing(false);
    }
  }

  const live = new Map((data ?? []).map((s) => [s.id, s]));
  const base = snapshot ?? data ?? [];

  return (
    <ScrollView
      style={{ backgroundColor: c.groupedBackground }}
      contentContainerStyle={{ paddingTop: topInsetFor(insets.top) + 52, paddingBottom: tabBarSpace + 16 }}
      contentInsetAdjustmentBehavior="automatic"
      refreshControl={<RefreshControl refreshing={refreshing} onRefresh={onRefresh} tintColor={c.textSecondary} />}>
      <Text variant="largeTitle" accessibilityRole="header" style={{ paddingHorizontal: 16, paddingBottom: 4 }}>
        {t('skills.title')}
      </Text>
      <Text variant="callout" tone="secondary" style={{ paddingHorizontal: 16, paddingBottom: 8 }}>
        {t('skills.subtitle')}
      </Text>

      {isLoading ? (
        <Loading />
      ) : error ? (
        <ErrorState message={error.message} onRetry={refetch} />
      ) : (
        sections.map((s) => {
          const items = base
            .filter((k) => (s.id === 'enabled' ? k.enabled : !k.enabled && k.section === s.id))
            .map((k) => live.get(k.id) ?? k);
          if (!items.length) return null;
          return (
            <View key={s.id}>
              <Text variant="footnote" tone="secondary" style={{ marginTop: 18, marginBottom: 6, marginHorizontal: 32 }}>
                {s.title.toUpperCase()}
              </Text>
              <View style={{ marginHorizontal: 16, backgroundColor: c.card, borderRadius: radius.group, overflow: 'hidden' }}>
                {items.map((k, i) => (
                  <SkillRow key={k.id} skill={k} last={i === items.length - 1} onToggle={(enabled) => toggle.mutate({ id: k.id, enabled })} />
                ))}
              </View>
            </View>
          );
        })
      )}
    </ScrollView>
  );
}

function SkillRow({ skill, last, onToggle }: { skill: Skill; last: boolean; onToggle: (v: boolean) => void }) {
  const c = useColors();
  const t = useT();
  const tint = skill.author ? personTints[skill.author.tint % personTints.length] : null;
  return (
    <View
      style={{ flexDirection: 'row', alignItems: 'center', gap: 12, paddingHorizontal: 16, paddingVertical: 8, borderBottomWidth: last ? 0 : 1, borderBottomColor: c.separator }}>
      {tint && skill.author ? (
        <View style={{ width: 32, height: 32, borderRadius: 16, backgroundColor: tint.bg, alignItems: 'center', justifyContent: 'center' }}>
          <Text weight="semibold" color={tint.ink}>
            {skill.author.initials}
          </Text>
        </View>
      ) : (
        <View style={{ width: 32, height: 32, borderRadius: 8, backgroundColor: skill.color, alignItems: 'center', justifyContent: 'center' }}>
          <Icon name={skill.icon} size={18} color="#FFFFFF" strokeWidth={2} />
        </View>
      )}
      <View style={{ flex: 1, minWidth: 0 }}>
        <Text>{skill.title}</Text>
        <Text variant="footnote" tone="secondary" numberOfLines={2}>
          {skill.subtitle}
        </Text>
      </View>
      {skill.enabled ? (
        <Toggle label={skill.title} value onValueChange={onToggle} />
      ) : (
        <Tap
          haptic
          onPress={() => onToggle(true)}
          accessibilityLabel={t('skills.addA11y', skill.title)}
          style={{ height: 30, paddingHorizontal: 14, borderRadius: 15, backgroundColor: c.accentSoft, justifyContent: 'center' }}>
          <Text variant="subhead" weight="semibold" tone="accent">
            {t('skills.add')}
          </Text>
        </Tap>
      )}
    </View>
  );
}
