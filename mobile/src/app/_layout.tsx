import { Onest_400Regular, Onest_500Medium, Onest_600SemiBold, Onest_700Bold, useFonts } from '@expo-google-fonts/onest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DarkTheme, DefaultTheme, Stack, ThemeProvider } from 'expo-router';
import * as SplashScreen from 'expo-splash-screen';
import { StatusBar } from 'expo-status-bar';
import { useEffect } from 'react';
import { Platform } from 'react-native';
import { GestureHandlerRootView } from 'react-native-gesture-handler';

import { useNotificationsRouting } from '@/lib/use-notifications';
import { useSettings } from '@/store/settings';
import type { ThemeColors } from '@/theme/tokens';
import { useColors, useIsDark } from '@/theme/use-theme';

// "Новый герой", "Настройки" и "Войти" are forms, not places in the chat
// list — a real formSheet (grabber, rounded top, dimmed list behind) reads
// right for them. `presentation` and the header's opacity are transition-
// time settings: the native stack must know them before the push starts, so
// they're declared here and not reactively from inside the screen. iOS only
// — formSheet falls back to a plain full-screen "modal" on Android, so there
// each screen keeps its own hand-drawn header instead.
function modalSheetOptions(c: ThemeColors) {
  return Platform.OS === 'ios'
    ? ({
        presentation: 'formSheet' as const,
        sheetAllowedDetents: [1],
        sheetGrabberVisible: true,
        headerShown: true,
        headerTransparent: false,
        headerShadowVisible: false,
        headerStyle: { backgroundColor: c.groupedBackground },
        headerTintColor: c.text,
      })
    : { headerShown: false };
}

SplashScreen.preventAutoHideAsync();

const queryClient = new QueryClient({
  defaultOptions: { queries: { staleTime: 15_000, retry: 1 } },
});

export default function RootLayout() {
  const [fontsLoaded] = useFonts({ Onest_400Regular, Onest_500Medium, Onest_600SemiBold, Onest_700Bold });
  const hydrated = useSettings((s) => s.hydrated);
  const dark = useIsDark();
  const c = useColors();
  const ready = fontsLoaded && hydrated;

  useEffect(() => {
    if (ready) SplashScreen.hideAsync();
  }, [ready]);

  useNotificationsRouting(queryClient);

  if (!ready) return null;

  const navTheme = dark ? DarkTheme : DefaultTheme;
  return (
    <GestureHandlerRootView style={{ flex: 1 }}>
      <QueryClientProvider client={queryClient}>
        <ThemeProvider value={{ ...navTheme, colors: { ...navTheme.colors, background: c.background, primary: c.accent } }}>
          <StatusBar style={dark ? 'light' : 'dark'} />
          <Stack
            screenOptions={{
              headerShown: false,
              contentStyle: { backgroundColor: c.background },
              // Never show the previous route's name ("(tabs)") as back-button text.
              headerBackButtonDisplayMode: 'minimal',
            }}>
            <Stack.Screen name="(tabs)" />
            {/* Link.AppleZoom's "grow from the launching button" effect needs a plain
                push — it doesn't engage under a modal presentation, so this one screen
                keeps that default. */}
            <Stack.Screen name="chat/[id]" />
            <Stack.Screen name="seatmap/[id]" />
            <Stack.Screen name="hero/new" options={modalSheetOptions(c)} />
            <Stack.Screen name="call/[id]" />
            <Stack.Screen name="settings" options={modalSheetOptions(c)} />
            <Stack.Screen name="sign-in" options={modalSheetOptions(c)} />
            <Stack.Screen name="enable-notifications" options={modalSheetOptions(c)} />
          </Stack>
        </ThemeProvider>
      </QueryClientProvider>
    </GestureHandlerRootView>
  );
}
