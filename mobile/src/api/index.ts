import { useSettings } from '@/store/settings';

import { HttpApi } from './http';
import { MockApi } from './mock';
import type { ZizApi } from './types';

const demo = new MockApi();
let cached: { key: string; api: HttpApi } | null = null;

export function useApi(): ZizApi {
  const mode = useSettings((s) => s.mode);
  const serverUrl = useSettings((s) => s.serverUrl);
  const token = useSettings((s) => s.token);
  if (mode !== 'server' || !serverUrl || !token) return demo;
  const key = `${serverUrl}|${token}`;
  if (cached?.key !== key) cached = { key, api: new HttpApi(serverUrl, token, (nextToken) => useSettings.getState().setToken(nextToken)) };
  return cached.api;
}

export * from './types';
