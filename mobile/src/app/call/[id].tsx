import { RecordingPresets, requestRecordingPermissionsAsync, setAudioModeAsync, useAudioRecorder, useAudioRecorderState } from 'expo-audio';
import { router, useLocalSearchParams } from 'expo-router';
import { useState } from 'react';
import { Platform, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { useApi } from '@/api';
import { useSendVoice } from '@/api/queries';
import { Tap } from '@/components/ui/pressable';
import { AIBadge } from '@/components/ui/ai-badge';
import { VoicePlayer } from '@/components/chat/voice-player';
import type { Message } from '@/api/types';
import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { useColors } from '@/theme/use-theme';

export default function VoiceScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const c = useColors();
  const t = useT();
  const insets = useSafeAreaInsets();
  const api = useApi();
  const recorder = useAudioRecorder(RecordingPresets.HIGH_QUALITY);
  const state = useAudioRecorderState(recorder);
  const send = useSendVoice(id);
  const [recordingUri, setRecordingUri] = useState<string | null>(null);
  const [error, setError] = useState('');
  const [replies, setReplies] = useState<Message[]>([]);
  const [sent, setSent] = useState(false);
  async function start() {
    try {
      setError('');
      send.reset();
      const permission = await requestRecordingPermissionsAsync();
      if (!permission.granted) { setError(t('hero.micDenied')); return; }
      await setAudioModeAsync({ allowsRecording: true, playsInSilentMode: true });
      await recorder.prepareToRecordAsync();
      recorder.record();
      setRecordingUri(null);
      setReplies([]);
      setSent(false);
    } catch { setError(t('hero.voiceError')); }
  }
  async function stop() {
    try {
      await recorder.stop();
      await setAudioModeAsync({ allowsRecording: false, playsInSilentMode: true });
      setRecordingUri(recorder.uri);
    } catch { setError(t('hero.voiceError')); }
  }
  return <View style={{ flex: 1, backgroundColor: c.background, padding: 24, paddingTop: insets.top + 24, gap: 20 }}>
    <View style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
      <Text variant="largeTitle">{t('hero.voiceTitle')}</Text>
      <AIBadge />
    </View>
    <Text tone="secondary">{api.isDemo ? t('hero.demoVoice') : Platform.OS === 'web' ? t('hero.webVoice') : t('hero.voiceIntro')}</Text>
    {!api.isDemo && Platform.OS !== 'web' ? <>
      <Tap onPress={state.isRecording ? stop : start} disabled={send.isPending}><Text color={c.accent}>{state.isRecording ? t('hero.stopRecording') : t('hero.record')}</Text></Tap>
      {recordingUri && !state.isRecording ? <Tap disabled={send.isPending} onPress={() => send.mutate(recordingUri, { onSuccess: (result) => { setRecordingUri(null); setReplies(result.replies); setSent(true); } })}><Text color={c.accent}>{send.isPending ? t('hero.sending') : t('hero.sendVoice')}</Text></Tap> : null}
    </> : null}
    {sent ? <View style={{ gap: 12 }}>
      <Text weight="semibold">{t('hero.voiceReply')}</Text>
      <Text tone="secondary">{t('hero.voiceTemporary')}</Text>
      {replies.map((reply) => reply.type === 'voice' && reply.uri
        ? <VoicePlayer key={reply.id} uri={reply.uri} text={reply.text} />
        : reply.type === 'text' ? <Text key={reply.id}>{reply.text}</Text> : null)}
      {!replies.some((reply) => (reply.type === 'voice' && reply.uri) || reply.type === 'text') ? <Text tone="secondary">{t('hero.voiceNoReply')}</Text> : null}
    </View> : null}
    {error || send.error ? <Text tone="danger">{error || send.error?.message}</Text> : null}
    <Tap onPress={() => router.back()}><Text>{t('hero.cancel')}</Text></Tap>
  </View>;
}
