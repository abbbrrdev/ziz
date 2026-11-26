import { useQueryClient } from '@tanstack/react-query';
import { router, Stack } from 'expo-router';
import { useEffect, useState } from 'react';
import { ActivityIndicator, KeyboardAvoidingView, Platform, ScrollView, TextInput, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { auth } from '@/api/http';
import { Group } from '@/components/ui/controls';
import { Glass } from '@/components/ui/glass';
import { Icon } from '@/components/ui/icon';
import { Tap } from '@/components/ui/pressable';
import { Text } from '@/components/ui/text';
import { useT } from '@/i18n';
import { supportsPush } from '@/lib/push';
import { useSettings } from '@/store/settings';
import { fonts } from '@/theme/tokens';
import { useColors } from '@/theme/use-theme';

type Step = 'idle' | 'code';

const RESEND_COOLDOWN_MS = 60_000;

// Normalizes what the person typed right before it's sent to the server:
// a bare username with no "@" and no digits becomes "@username"; a phone
// number in any common form (8777…, 7777…, +7 777 …) becomes "+7XXXXXXXXXX".
// Anything that already looks like an email or @handle is left alone.
function normalizeHandleInput(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed || trimmed.includes('@')) return trimmed;
  const digits = trimmed.replace(/\D/g, '');
  if (digits.length === 0) return `@${trimmed}`;
  let d = digits;
  if (d.length === 11 && d[0] === '8') d = `7${d.slice(1)}`;
  if (d.length === 11 && d[0] === '7') return `+${d}`;
  return trimmed;
}

// A dedicated sign-in screen: one prominent field (number or Telegram
// login), the code once requested, and — since this is the one place a
// person might land without meaning to connect anything — a clear way back
// to the demo without typing a thing.
export default function SignInScreen() {
  const c = useColors();
  const insets = useSafeAreaInsets();
  const qc = useQueryClient();
  const s = useSettings();
  const t = useT();

  const [url, setUrl] = useState(s.serverUrl);
  const [showAddress, setShowAddress] = useState(false);
  const [handle, setHandle] = useState('');
  const [code, setCode] = useState('');
  const [step, setStep] = useState<Step>('idle');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);
  const [resendAt, setResendAt] = useState<number | null>(null);
  const [now, setNow] = useState(() => Date.now());

  const secondsLeft = resendAt ? Math.max(0, Math.ceil((resendAt - now) / 1000)) : 0;
  const canResend = step === 'code' && secondsLeft <= 0;

  // Ticks the resend countdown once a second, stopping itself the moment the
  // cooldown ends — never runs idle in the background past that.
  useEffect(() => {
    if (step !== 'code' || !resendAt) return;
    const id = setInterval(() => {
      const next = Date.now();
      setNow(next);
      if (next >= resendAt) clearInterval(id);
    }, 1000);
    return () => clearInterval(id);
  }, [step, resendAt]);

  function onHandleChange(value: string) {
    setHandle(value);
    // Editing the handle after a code was requested means that code is for
    // a different person now — start over rather than verify the wrong one.
    if (step === 'code') {
      setStep('idle');
      setCode('');
      setResendAt(null);
      setInfo(null);
      setError(null);
    }
  }

  async function run(fn: () => Promise<void>) {
    setBusy(true);
    setError(null);
    try {
      await fn();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const sendCode = () =>
    run(async () => {
      s.setServer(url);
      const base = url.trim().replace(/\/+$/, '');
      const res = await auth.start(base, normalizeHandleInput(handle));
      setInfo(
        res.channel ? t('signIn.codeSentTo', channelName(res.channel)) : t('signIn.codeWillArrive'),
      );
      setStep('code');
      setResendAt(Date.now() + RESEND_COOLDOWN_MS);
    });

  const verify = () =>
    run(async () => {
      const base = url.trim().replace(/\/+$/, '');
      const res = await auth.verify(base, normalizeHandleInput(handle), code.trim());
      s.setToken(res.token);
      qc.clear();
      // "запрос разрешения ... после входа на сервер" — show the
      // notifications screen once, replacing this one, instead of just
      // going back; it calls router.back() itself once the person answers.
      if (supportsPush() && !s.notificationsPromptShown) {
        router.replace('/enable-notifications');
      } else {
        router.back();
      }
    });

  const stayInDemo = () => {
    s.setMode('demo');
    router.back();
  };

  const field = { flex: 1, fontFamily: fonts.regular, fontSize: 16, color: c.text, paddingVertical: 12 } as const;
  const sheet = Platform.OS === 'ios';

  return (
    <View style={{ flex: 1, backgroundColor: c.groupedBackground }}>
      {sheet ? (
        <Stack.Screen
          options={{
            headerTitle: t('signIn.title'),
            headerLeft: () => null,
            headerRight: () => (
              <Tap onPress={() => router.back()} accessibilityLabel={t('signIn.close')}>
                <Glass interactive style={{ width: 36, height: 36, borderRadius: 18, alignItems: 'center', justifyContent: 'center' }}>
                  <Icon name="close" size={14} color={c.text} strokeWidth={2.4} />
                </Glass>
              </Tap>
            ),
          }}
        />
      ) : null}
      {!sheet ? (
        <View style={{ flexDirection: 'row', alignItems: 'center', paddingHorizontal: 16, paddingTop: insets.top + 8, paddingBottom: 6 }}>
          <View style={{ flex: 1 }} />
          <Text variant="headline" accessibilityRole="header">
            {t('signIn.title')}
          </Text>
          <View style={{ flex: 1, alignItems: 'flex-end' }}>
            <Tap onPress={() => router.back()} accessibilityLabel={t('signIn.close')}>
              <Glass interactive style={{ width: 44, height: 44, borderRadius: 22, alignItems: 'center', justifyContent: 'center' }}>
                <Icon name="close" size={16} color={c.text} strokeWidth={2.4} />
              </Glass>
            </Tap>
          </View>
        </View>
      ) : null}

      <KeyboardAvoidingView style={{ flex: 1 }} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
        <ScrollView contentContainerStyle={{ paddingBottom: insets.bottom + 32 }} keyboardShouldPersistTaps="handled">
          <Text variant="largeTitle" style={{ paddingHorizontal: 16, paddingTop: 6, paddingBottom: 4 }} accessibilityRole="header">
            {t('signIn.heading')}
          </Text>
          <Text variant="callout" tone="secondary" style={{ paddingHorizontal: 16, paddingBottom: 18 }}>
            {t('signIn.subheading')}
          </Text>

          <Group>
            <View style={{ paddingHorizontal: 16, paddingVertical: 4, borderBottomWidth: 1, borderBottomColor: c.separator }}>
              <TextInput
                value={handle}
                onChangeText={onHandleChange}
                placeholder={t('signIn.contactPlaceholder')}
                placeholderTextColor={c.textMuted}
                autoCapitalize="none"
                autoCorrect={false}
                autoFocus
                accessibilityLabel={t('signIn.contactA11y')}
                style={[field, { fontSize: 20, paddingVertical: 16 }]}
              />
            </View>
            {step === 'code' ? (
              <>
                <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12, paddingHorizontal: 16 }}>
                  <Text style={{ width: 82 }}>{t('signIn.codeLabel')}</Text>
                  <TextInput
                    value={code}
                    onChangeText={setCode}
                    placeholder={t('signIn.codePlaceholder')}
                    placeholderTextColor={c.textMuted}
                    keyboardType="number-pad"
                    textContentType="oneTimeCode"
                    autoComplete="one-time-code"
                    maxLength={6}
                    accessibilityLabel={t('signIn.codeA11y')}
                    style={[field, { letterSpacing: 4 }]}
                  />
                </View>
                <Tap
                  haptic
                  disabled={busy || !canResend}
                  onPress={sendCode}
                  accessibilityLabel={t('signIn.resendA11y')}
                  accessibilityState={{ disabled: busy || !canResend }}
                  style={{ paddingHorizontal: 16, paddingTop: 2, paddingBottom: 12 }}>
                  <Text variant="footnote" tone={canResend ? 'accent' : 'secondary'} weight={canResend ? 'medium' : 'regular'}>
                    {canResend ? t('signIn.resend') : t('signIn.resendIn', secondsLeft)}
                  </Text>
                </Tap>
              </>
            ) : null}
          </Group>

          <Tap scaleTo={1} onPress={() => setShowAddress((v) => !v)} accessibilityLabel={t('signIn.serverAddressA11y')} style={{ marginTop: 12, marginHorizontal: 16 }}>
            <Text variant="footnote" tone="secondary">
              {t('signIn.serverLine', url.replace(/^https?:\/\//, ''))}
            </Text>
          </Tap>
          {showAddress ? (
            <Group>
              <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12, paddingHorizontal: 16 }}>
                <Text style={{ width: 82 }}>{t('signIn.addressLabel')}</Text>
                <TextInput
                  value={url}
                  onChangeText={setUrl}
                  placeholder="https://ziz.kz"
                  placeholderTextColor={c.textMuted}
                  autoCapitalize="none"
                  autoCorrect={false}
                  keyboardType="url"
                  accessibilityLabel={t('signIn.addressA11y')}
                  style={field}
                />
              </View>
            </Group>
          ) : null}

          <Tap
            haptic
            disabled={busy || !url || !handle || (step === 'code' && code.length < 6)}
            onPress={step === 'code' ? verify : sendCode}
            style={{
              marginHorizontal: 16, marginTop: 20, height: 50, borderRadius: 14, backgroundColor: c.accent,
              alignItems: 'center', justifyContent: 'center', opacity: busy || !url || !handle ? 0.5 : 1,
            }}>
            {busy ? (
              <ActivityIndicator color="#FFFFFF" />
            ) : (
              <Text weight="semibold" tone="inverse">
                {step === 'code' ? t('signIn.submitLogin') : t('signIn.submitGetCode')}
              </Text>
            )}
          </Tap>

          {error ? (
            <Text variant="footnote" tone="danger" style={{ marginTop: 10, marginHorizontal: 32 }}>
              {error}
            </Text>
          ) : null}
          {info ? (
            <Text variant="footnote" tone="secondary" style={{ marginTop: 10, marginHorizontal: 32 }}>
              {info}
            </Text>
          ) : null}
          <Text variant="footnote" tone="secondary" style={{ marginTop: 10, marginHorizontal: 32 }}>
            {t('signIn.footerHint')}
          </Text>

          <View style={{ marginTop: 28, marginHorizontal: 16, borderTopWidth: 1, borderTopColor: c.separator, paddingTop: 20 }}>
            <Tap
              scaleTo={0.98}
              onPress={stayInDemo}
              accessibilityLabel={t('signIn.stayDemoA11y')}
              style={{ height: 50, borderRadius: 14, backgroundColor: c.fill, alignItems: 'center', justifyContent: 'center' }}>
              <Text weight="semibold">{t('signIn.demoMode')}</Text>
            </Tap>
            <Text variant="footnote" tone="secondary" style={{ textAlign: 'center', marginTop: 8, marginHorizontal: 16 }}>
              {t('signIn.demoHint')}
            </Text>
          </View>
        </ScrollView>
      </KeyboardAvoidingView>
    </View>
  );
}

function channelName(ch: string) {
  return { telegram: 'Telegram', whatsapp: 'WhatsApp', imessage: 'iMessage' }[ch] ?? ch;
}
