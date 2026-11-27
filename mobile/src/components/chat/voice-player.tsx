import { useAudioPlayer, useAudioPlayerStatus } from 'expo-audio';
import { View } from 'react-native';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { useColors } from '@/theme/use-theme';

export function VoicePlayer({ uri, text }: { uri: string; text?: string }) {
  const player = useAudioPlayer(uri);
  const status = useAudioPlayerStatus(player);
  const t = useT();
  const c = useColors();
  return <View style={{ gap: 6 }}>
    <Tap onPress={() => { if (status.playing) player.pause(); else { if (status.didJustFinish) player.seekTo(0); player.play(); } }}><Text color={c.accent}>{status.playing ? t('hero.pause') : t('hero.play')}</Text></Tap>
    {status.error ? <Text tone="danger">{t('hero.playError')}</Text> : null}
    {text ? <Text>{text}</Text> : null}
  </View>;
}
