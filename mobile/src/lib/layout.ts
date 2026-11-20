import { Platform } from 'react-native';

// NativeTabs already clears its own tab bar for the first scroll view on a
// tab screen — automatic content-inset adjustment on iOS, an automatic
// bottom-safe-area wrapper on Android (both on by default, as long as the
// screen doesn't set contentInsetAdjustmentBehavior="never"). This is just
// the extra breathing room requested on top of that. The web tab bar is a
// custom floating glass bar, not NativeTabs, so it needs real clearance.
export const tabBarSpace = Platform.OS === 'web' ? 120 : 16;

// Content-inset-adjustment="automatic" already adds the top safe-area inset
// on iOS (it adjusts for every edge the view's safe area touches, not just
// the bottom tab bar) — adding `insets.top` again on top of it doubles the
// gap. Android/web have no such automatic top adjustment, so they still need
// it added by hand.
export function topInsetFor(insetsTop: number) {
  return Platform.OS === 'ios' ? 0 : insetsTop;
}
