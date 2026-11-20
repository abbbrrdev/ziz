import { View } from 'react-native';

import type { Avatar as AvatarSpec, Chat } from '@/api/types';
import { fonts, heroColor, personTints } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

import { Icon, ZizMark } from './icon';
import { Text } from './text';

// The server is the source of truth for most avatars, but the "ziz" chat is
// special-cased client-side: whatever shape the server sends for it (an
// older server version, a format change), the mark must never disappear.
export function chatAvatar(chat: Pick<Chat, 'kind' | 'avatar'>): AvatarSpec {
  return chat.kind === 'ziz' ? { kind: 'ziz' } : chat.avatar;
}

export function Avatar({ avatar, size = 52, ring }: { avatar: AvatarSpec; size?: number; ring?: string }) {
  const c = useColors();
  const base = {
    width: size,
    height: size,
    borderRadius: size / 2,
    alignItems: 'center' as const,
    justifyContent: 'center' as const,
    ...(ring ? { borderWidth: 2, borderColor: ring } : null),
  };

  switch (avatar.kind) {
    case 'ziz':
      return (
        <View style={[base, { backgroundColor: '#111114' }]} accessibilityLabel="Ziz">
          <ZizMark size={size * 0.54} />
        </View>
      );
    case 'hero': {
      const hc = heroColor(avatar.color);
      return (
        <View style={[base, { backgroundColor: hc.bg }]}>
          <Icon name={avatar.icon} size={size * 0.5} color={hc.ink} strokeWidth={size > 60 ? 1.6 : 1.9} />
        </View>
      );
    }
    case 'person': {
      const t = personTints[avatar.tint % personTints.length];
      return (
        <View style={[base, { backgroundColor: t.bg }]}>
          <Text style={{ fontSize: size * 0.38, lineHeight: size * 0.5, fontFamily: fonts.semibold }} color={t.ink}>
            {avatar.initials}
          </Text>
        </View>
      );
    }
    case 'group': {
      const small = Math.round(size * 0.58);
      const shown = avatar.members.slice(0, 4);
      return (
        <View style={{ flexDirection: 'row' }}>
          {shown.map((m, i) => (
            <View key={i} style={{ marginLeft: i === 0 ? 0 : -small * 0.33 }}>
              <Avatar avatar={m} size={small} ring={c.background} />
            </View>
          ))}
        </View>
      );
    }
    default:
      // Server sent an avatar shape this build doesn't know — show the
      // brand mark instead of an empty circle.
      return (
        <View style={[base, { backgroundColor: '#111114' }]} accessibilityLabel="Ziz">
          <ZizMark size={size * 0.54} />
        </View>
      );
  }
}

// Square group tile used in the chat list (initials of the group name).
export function GroupTile({ title, size = 52 }: { title: string; size?: number }) {
  const t = personTints[0];
  const words = title.split(/\s+/);
  // "ДР Даника" → "ДР": a short all-caps first word is already an abbreviation.
  const initials = /^[\p{Lu}\d]{2,3}$/u.test(words[0] ?? '')
    ? words[0]
    : words.map((w) => w[0]).join('').slice(0, 2).toUpperCase();
  return (
    <View style={{ width: size, height: size, borderRadius: size / 2, backgroundColor: t.bg, alignItems: 'center', justifyContent: 'center' }}>
      <Text weight="semibold" color={t.ink} style={{ fontSize: size * 0.36 }}>
        {initials}
      </Text>
    </View>
  );
}
