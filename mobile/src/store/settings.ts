import Constants from 'expo-constants';
import { create } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';

import { kvStorage } from './storage';

export type Mode = 'demo' | 'server';
export type Appearance = 'system' | 'light' | 'dark';
export type LanguageSetting = 'system' | 'ru' | 'kk' | 'en';

// Prefills the server address in Settings (app.json → expo.extra.defaultServerUrl).
const defaultServerUrl = (Constants.expoConfig?.extra?.defaultServerUrl as string | undefined) ?? '';

type SettingsState = {
  mode: Mode;
  serverUrl: string;
  token: string | null;
  appearance: Appearance;
  language: LanguageSetting;
  // notificationsPromptShown: the person already saw the "Чтобы Ziz мог
  // написать первым…" screen once (granted or "Не сейчас") — never show it
  // again automatically. Re-enabling afterward goes through Settings
  // instead, which can always ask again (the OS itself refuses to re-show
  // its own dialog after a denial, so this never spams a real prompt).
  notificationsPromptShown: boolean;
  hydrated: boolean;
  setServer: (serverUrl: string) => void;
  setToken: (token: string | null) => void;
  setMode: (mode: Mode) => void;
  setAppearance: (appearance: Appearance) => void;
  setLanguage: (language: LanguageSetting) => void;
  setNotificationsPromptShown: () => void;
  signOut: () => void;
};

export const useSettings = create<SettingsState>()(
  persist(
    (set) => ({
      mode: 'demo',
      serverUrl: defaultServerUrl,
      token: null,
      appearance: 'system',
      language: 'system',
      notificationsPromptShown: false,
      hydrated: false,
      setServer: (serverUrl) => set({ serverUrl: serverUrl.trim().replace(/\/+$/, '') }),
      setToken: (token) => set({ token, mode: token ? 'server' : 'demo' }),
      setMode: (mode) => set({ mode }),
      setAppearance: (appearance) => set({ appearance }),
      setLanguage: (language) => set({ language }),
      setNotificationsPromptShown: () => set({ notificationsPromptShown: true }),
      signOut: () => set({ token: null, mode: 'demo' }),
    }),
    {
      name: 'ziz-settings',
      storage: createJSONStorage(() => kvStorage),
      partialize: ({ mode, serverUrl, token, appearance, language, notificationsPromptShown }) => ({
        mode,
        serverUrl,
        token,
        appearance,
        language,
        notificationsPromptShown,
      }),
    },
  ),
);

// Web storage is synchronous, so hydration can finish before `useSettings`
// exists; check both ways instead of relying on onRehydrateStorage.
const markHydrated = () => useSettings.setState({ hydrated: true });
useSettings.persist.onFinishHydration(markHydrated);
if (useSettings.persist.hasHydrated()) markHydrated();
