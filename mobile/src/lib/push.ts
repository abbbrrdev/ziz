// Expo push token lifecycle: request permission, fetch the token, and keep
// the server's copy in sync. Demo mode never calls any of this — see
// store/settings.ts's `mode` and docs/architecture/mobile-api.md's push section.
import Constants from 'expo-constants';
import * as Device from 'expo-device';
import * as Notifications from 'expo-notifications';
import { Platform } from 'react-native';

import { push as pushApi } from '@/api/http';

export type PushPlatform = 'ios' | 'android';

function projectId(): string | undefined {
  const extra = Constants.expoConfig?.extra as { eas?: { projectId?: string } } | undefined;
  return extra?.eas?.projectId ?? Constants.easConfig?.projectId;
}

// supportsNotifications is false only on web — expo-notifications' local
// handler/listener APIs work in a simulator too (that's what lets
// `xcrun simctl push` be useful for testing, see mobile/docs/qa), even
// though no real Expo push token can ever be minted there.
export function supportsNotifications(): boolean {
  return Platform.OS !== 'web';
}

// supportsPush is false on web and in a simulator/emulator — Expo push
// tokens only exist for a real device.
export function supportsPush(): boolean {
  return supportsNotifications() && Device.isDevice;
}

export async function getPermissionStatus(): Promise<Notifications.PermissionStatus | 'unsupported'> {
  if (!supportsPush()) return 'unsupported';
  return (await Notifications.getPermissionsAsync()).status;
}

// requestToken asks for OS permission if it hasn't been decided yet — on
// iOS, asking again after a denial does not re-show the system dialog, it
// just returns 'denied' again, so this is always safe to call. Returns null
// when unsupported or the person declined.
async function requestToken(): Promise<{ token: string; platform: PushPlatform } | null> {
  if (!supportsPush()) return null;
  const current = await Notifications.getPermissionsAsync();
  let status = current.status;
  if (status !== Notifications.PermissionStatus.GRANTED) {
    status = (await Notifications.requestPermissionsAsync()).status;
  }
  if (status !== Notifications.PermissionStatus.GRANTED) return null;
  const id = projectId();
  const result = await Notifications.getExpoPushTokenAsync(id ? { projectId: id } : undefined);
  return { token: result.data, platform: Platform.OS === 'ios' ? 'ios' : 'android' };
}

// syncPushToken requests permission (prompting the OS dialog the first
// time) and, if granted, registers the resulting token with the server.
// Returns the token on success, null otherwise — never throws, a push
// hiccup must not block sign-in or app startup.
export async function syncPushToken(serverUrl: string, authToken: string): Promise<string | null> {
  try {
    const got = await requestToken();
    if (!got) return null;
    await pushApi.register(serverUrl, authToken, got.token, got.platform);
    return got.token;
  } catch {
    return null;
  }
}

// resyncIfAlreadyGranted re-registers the token without ever prompting —
// for app startup/foreground, where asking again would be the "повторно не
// дёргать" the task explicitly rules out.
export async function resyncIfAlreadyGranted(serverUrl: string, authToken: string): Promise<void> {
  if ((await getPermissionStatus()) !== Notifications.PermissionStatus.GRANTED) return;
  await syncPushToken(serverUrl, authToken);
}

// forgetPushToken unregisters this device's token on sign-out — best
// effort, since a network failure here must never block signing out.
export async function forgetPushToken(serverUrl: string, authToken: string): Promise<void> {
  try {
    if ((await getPermissionStatus()) !== Notifications.PermissionStatus.GRANTED) return;
    const id = projectId();
    const result = await Notifications.getExpoPushTokenAsync(id ? { projectId: id } : undefined);
    await pushApi.unregister(serverUrl, authToken, result.data);
  } catch {
    // best effort — the token will simply age out of relevance server-side
  }
}
