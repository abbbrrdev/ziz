// Wires the two push-notification entry points a person can hit: tapping
// one opens the chat named by the push, and one arriving while the app is open silently
// refreshes it instead of showing a banner — "при открытом приложении —
// обновить чат без баннера". Also re-registers the device's token on
// launch if permission was already granted in a previous session, without
// ever prompting again on its own.
import type { QueryClient } from '@tanstack/react-query';
import * as Notifications from 'expo-notifications';
import { router } from 'expo-router';
import { useEffect } from 'react';

import { useSettings } from '@/store/settings';

import { resyncIfAlreadyGranted, supportsNotifications, supportsPush } from './push';

// The chat screen already polls live while open (see api/queries.ts's
// useMessages), so a foreground push only needs to speed that up — never a
// banner, sound, or badge on top of a chat the person is already looking at.
// Web has no notification tray to configure this way, so skip it there.
if (supportsNotifications()) {
  Notifications.setNotificationHandler({
    handleNotification: async () => ({
      shouldShowBanner: false,
      shouldShowList: false,
      shouldPlaySound: false,
      shouldSetBadge: false,
    }),
  });
}

function chatIdFromResponse(response: Notifications.NotificationResponse): string {
  const id = response.notification.request.content.data?.chatId;
  return typeof id === 'string' && (id === 'ziz' || /^hero-[a-zA-Z0-9_-]+$/.test(id)) ? id : 'ziz';
}

export function useNotificationsRouting(queryClient: QueryClient) {
  const mode = useSettings((s) => s.mode);
  const serverUrl = useSettings((s) => s.serverUrl);
  const token = useSettings((s) => s.token);

  useEffect(() => {
    if (!supportsPush() || mode !== 'server' || !serverUrl || !token) return;
    resyncIfAlreadyGranted(serverUrl, token);
  }, [mode, serverUrl, token]);

  useEffect(() => {
    // Gated on supportsNotifications (not supportsPush): a simulator can't
    // hold a real Expo token but can still receive local test pushes via
    // `xcrun simctl push`, which these listeners must handle the same way.
    if (!supportsNotifications()) return;
    const received = Notifications.addNotificationReceivedListener(() => {
      queryClient.invalidateQueries();
    });
    let active = true;
    const handled = new Set<string>();
    const openChat = (response: Notifications.NotificationResponse) => {
      const identifier = response.notification.request.identifier;
      if (!active || handled.has(identifier)) return;
      handled.add(identifier);
      router.push({ pathname: '/chat/[id]', params: { id: chatIdFromResponse(response) } });
      Notifications.clearLastNotificationResponseAsync();
    };
    const responded = Notifications.addNotificationResponseReceivedListener(openChat);
    // The app may have been fully closed when the person tapped the
    // notification — that tap never reaches the listener above.
    Notifications.getLastNotificationResponseAsync().then((response) => {
      if (response) openChat(response);
    });
    return () => {
      active = false;
      received.remove();
      responded.remove();
    };
  }, [queryClient]);
}
