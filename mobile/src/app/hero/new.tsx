import { router, Stack, useLocalSearchParams } from 'expo-router';
import { useState } from 'react';
import { KeyboardAvoidingView, Platform, ScrollView, TextInput, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useCreateHero, useHeroActions, useHeroes } from '@/api/queries';
import type { Hero, HeroIcon, Visibility } from '@/api/types';
import { Avatar } from '@/components/ui/avatar';
import { Chip, Group, Row, SectionLabel, Toggle } from '@/components/ui/controls';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Segmented } from '@/components/ui/segmented';
import { Text } from '@/components/ui/text';
import { useT, type TranslationKey } from '@/i18n';
import { fonts, heroColors, type HeroColorId } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

const icons: HeroIcon[] = ['rocket', 'bolt', 'steppe', 'flask', 'pot'];
// Trait/voice choices become part of the hero's persona sent to the
// server (see create.mutate below) — a model-facing descriptor, not pure
// interface chrome, so (like server/internal/agent's tool descriptions)
// these stay Russian rather than being split from what's actually stored.
const traits = ['Весёлый', 'Любопытный', 'Мудрый', 'С сарказмом', 'Строгий'];
const traitKeys: TranslationKey[] = ['hero.traitFun', 'hero.traitCurious', 'hero.traitWise', 'hero.traitSarcastic', 'hero.traitStrict'];
const voiceKeys: TranslationKey[] = ['hero.voiceBright', 'hero.voiceEnergetic', 'hero.voiceCalm', 'hero.voiceWarm', 'hero.voiceSlow'];
const voices = ['Звонкий, быстрый', 'Бодрый, громкий', 'Низкий, спокойный', 'Тёплый', 'Неторопливый'];
const heroColorNameKeys: Record<HeroColorId, TranslationKey> = {
  blue: 'hero.color.blue', yellow: 'hero.color.yellow', sand: 'hero.color.sand', mint: 'hero.color.mint', pink: 'hero.color.pink',
};

export default function NewHeroScreen() {
  const { id } = useLocalSearchParams<{ id?: string }>();
  const heroes = useHeroes();
  if (id && !heroes.data) return null;
  const existing = heroes.data?.find((h) => h.id === id && h.mine);
  if (id && !existing) return null;
  return <HeroForm key={id ?? 'new'} existing={existing} />;
}

function HeroForm({ existing }: { existing?: Hero }) {
  const c = useColors();
  const t = useT();
  const insets = useSafeAreaInsets();
  const create = useCreateHero();
  const actions = useHeroActions();

  const [color, setColor] = useState<HeroColorId>((existing?.color as HeroColorId) ?? 'blue');
  const [icon, setIcon] = useState<HeroIcon>(existing?.icon ?? 'rocket');
  const [name, setName] = useState(existing?.name ?? '');
  const [bio, setBio] = useState(existing?.bio ?? '');
  const [picked, setPicked] = useState<string[]>(existing?.traits ?? ['Весёлый', 'Любопытный']);
  const [voice, setVoice] = useState(existing?.voice ?? voices[0]);
  const [voiceOpen, setVoiceOpen] = useState(false);
  const [writesFirst, setWritesFirst] = useState(existing?.writesFirst ?? false);
  const [canCall, setCanCall] = useState(existing?.canCall ?? false);
  const [visibility, setVisibility] = useState<Visibility>(existing?.visibility ?? 'me');

  const ready = name.trim().length >= 2 && bio.trim().length >= 10 && !create.isPending && !actions.update.isPending;

  function save() {
    if (!ready) return;
    const input = { name: name.trim(), bio: bio.trim(), color, icon, traits: picked, voice, writesFirst, canCall, visibility };
    if (existing) actions.update.mutate({ id: existing.id, input }, { onSuccess: () => router.back() });
    else create.mutate(input, { onSuccess: ({ chat }) => router.replace(`/chat/${chat.id}`) });
  }

  const nextIcon = () => setIcon(icons[(icons.indexOf(icon) + 1) % icons.length]);
  // A real formSheet gets its header (and grabber) from the native stack —
  // no room for the status bar to be a problem. formSheet falls back to a
  // plain full-screen "modal" on Android, so there the hand-drawn header
  // stays, just with a correct safe-area top inset. presentation/headerShown
  // themselves are set statically in _layout.tsx (a transition-time setting,
  // too late to change reactively once this screen starts pushing); only the
  // header's own title/buttons — ordinary dynamic content — are set here.
  const sheet = Platform.OS === 'ios';

  return (
    <View style={{ flex: 1, backgroundColor: c.groupedBackground }}>
      {sheet ? (
        <Stack.Screen
          options={{
            headerTitle: existing ? t('hero.edit') : t('hero.newHero'),
            headerLeft: () => (
              <Tap onPress={() => router.back()} accessibilityLabel={t('hero.cancel')}>
                <Glass interactive style={{ width: 36, height: 36, borderRadius: 18, alignItems: 'center', justifyContent: 'center' }}>
                  <Icon name="close" size={14} color={c.text} strokeWidth={2.4} />
                </Glass>
              </Tap>
            ),
            headerRight: () => (
              <Tap onPress={save} disabled={!ready} accessibilityLabel={t('hero.done')} accessibilityState={{ disabled: !ready }} haptic>
                <Glass interactive tint={ready ? c.accent : c.border} style={{ width: 36, height: 36, borderRadius: 18, alignItems: 'center', justifyContent: 'center' }}>
                  <Icon name="check" size={16} color="#FFFFFF" strokeWidth={2.6} />
                </Glass>
              </Tap>
            ),
          }}
        />
      ) : null}
      {!sheet ? (
        <View style={{ flexDirection: 'row', alignItems: 'center', paddingHorizontal: 16, paddingTop: insets.top + 8, paddingBottom: 6 }}>
          <View style={{ flex: 1 }}>
            <Tap onPress={() => router.back()} accessibilityLabel={t('hero.cancel')}>
              <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="close" size={16} color={c.text} strokeWidth={2.4} />
              </Glass>
            </Tap>
          </View>
          <Text variant="headline" accessibilityRole="header">
            {existing ? t('hero.edit') : t('hero.newHero')}
          </Text>
          <View style={{ flex: 1, alignItems: 'flex-end' }}>
            <Tap onPress={save} disabled={!ready} accessibilityLabel={t('hero.done')} accessibilityState={{ disabled: !ready }} haptic>
              <Glass interactive tint={ready ? c.accent : c.border} style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="check" size={18} color="#FFFFFF" strokeWidth={2.6} />
              </Glass>
            </Tap>
          </View>
        </View>
      ) : null}

      <KeyboardAvoidingView style={{ flex: 1 }} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
        <ScrollView contentContainerStyle={{ paddingBottom: insets.bottom + 32 }} keyboardShouldPersistTaps="handled" keyboardDismissMode="interactive">
          <View style={{ alignItems: 'center', gap: 12, paddingTop: 10, paddingBottom: 16 }}>
            <Tap onPress={nextIcon} haptic accessibilityLabel={t('hero.changeIconA11y')}>
              <Avatar avatar={{ kind: 'hero', icon, color }} size={96} />
            </Tap>
            <View accessibilityRole="radiogroup" accessibilityLabel={t('hero.colorA11y')} style={{ flexDirection: 'row', gap: 10 }}>
              {heroColors.map((hc) => {
                const on = hc.id === color;
                return (
                  <Tap
                    key={hc.id}
                    haptic
                    accessibilityRole="radio"
                    accessibilityLabel={t(heroColorNameKeys[hc.id])}
                    accessibilityState={{ checked: on }}
                    onPress={() => setColor(hc.id)}
                    style={{ width: 30, height: 30, borderRadius: 15, backgroundColor: hc.bg, borderWidth: 2, borderColor: on ? c.text : c.card }}
                  />
                );
              })}
            </View>
            <Text variant="caption" tone="secondary">
              {t('hero.tapHint')}
            </Text>
          </View>

          <Group>
            <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12, paddingHorizontal: 16, minHeight: 46, borderBottomWidth: 1, borderBottomColor: c.separator }}>
              <Text style={{ width: 64 }}>{t('hero.nameLabel')}</Text>
              <TextInput
                value={name}
                onChangeText={setName}
                placeholder={t('hero.namePlaceholder')}
                placeholderTextColor={c.textMuted}
                accessibilityLabel={t('hero.nameA11y')}
                maxLength={32}
                style={{ flex: 1, fontFamily: fonts.regular, fontSize: 16, color: c.text, paddingVertical: 12 }}
              />
            </View>
            <View style={{ paddingHorizontal: 16, paddingVertical: 10, gap: 4 }}>
              <Text>{t('hero.whoLabel')}</Text>
              <TextInput
                value={bio}
                onChangeText={setBio}
                multiline
                placeholder={t('hero.bioPlaceholder')}
                placeholderTextColor={c.textMuted}
                accessibilityLabel={t('hero.bioA11y')}
                maxLength={400}
                style={{ minHeight: 66, fontFamily: fonts.regular, fontSize: 15, lineHeight: 20, color: c.textTertiary, textAlignVertical: 'top', padding: 0 }}
              />
            </View>
          </Group>

          <SectionLabel>{t('hero.sectionCharacter')}</SectionLabel>
          <View style={{ marginHorizontal: 16, flexDirection: 'row', flexWrap: 'wrap', gap: 8 }}>
            {traits.map((trait, index) => {
              const on = picked.includes(trait);
              return <Chip key={trait} label={t(traitKeys[index])} selected={on} onPress={() => setPicked(on ? picked.filter((x) => x !== trait) : [...picked, trait])} />;
            })}
          </View>

          <View style={{ height: 18 }} />
          <Group>
            <Row title={t('hero.voiceLabel')} detail={t(voiceKeys[Math.max(0, voices.indexOf(voice))])} onPress={() => setVoiceOpen((v) => !v)} />
            {voiceOpen ? (
              <View>
                {voices.map((v, index) => (
                  <Tap
                    key={v}
                    scaleTo={1}
                    accessibilityRole="radio"
                    accessibilityState={{ checked: v === voice }}
                    onPress={() => { setVoice(v); setVoiceOpen(false); }}
                    style={{ minHeight: 44, paddingLeft: 32, paddingRight: 16, flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', borderBottomWidth: 1, borderBottomColor: c.separator, backgroundColor: c.fill }}>
                    <Text variant="callout">{t(voiceKeys[index])}</Text>
                    {v === voice ? <Icon name="check" size={16} color={c.accent} strokeWidth={2.4} /> : null}
                  </Tap>
                ))}
              </View>
            ) : null}
            <Row title={t('hero.writesFirst')} right={<Toggle label={t('hero.writesFirst')} value={writesFirst} onValueChange={setWritesFirst} />} />
            <Row title={t('hero.canCall')} right={<Toggle label={t('hero.canCall')} value={canCall} onValueChange={setCanCall} />} last />
          </Group>

          <SectionLabel>{t('hero.sectionWhoSees')}</SectionLabel>
          <Segmented
            grouped
            label={t('hero.whoSeesLabel')}
            value={visibility}
            onChange={setVisibility}
            options={[
              { value: 'me', label: t('hero.visMe') },
              { value: 'friends', label: t('hero.visFriends') },
              { value: 'all', label: t('hero.visAll') },
            ]}
            style={{ marginHorizontal: 16 }}
          />
          <Text variant="footnote" tone="secondary" style={{ marginTop: 12, marginHorizontal: 32 }}>
            {t('hero.disclaimer')}
            {'\n'}{t('hero.visibilityInfo')}
          </Text>
          {create.error || actions.update.error ? (
            <Text variant="footnote" tone="danger" style={{ marginTop: 12, marginHorizontal: 32 }}>
              {(create.error ?? actions.update.error)?.message}
            </Text>
          ) : null}
        </ScrollView>
      </KeyboardAvoidingView>
    </View>
  );
}
