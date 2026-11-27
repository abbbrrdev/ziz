// Real Ziz server client. Endpoints are specified in
// docs/tasks/48-mobile-api.md; keep both in sync.
import { currentLanguage, t } from '@/i18n';

import { ApiError, type Chat, type Hero, type Message, type NewHero, type SendResult, type Skill, type ZizApi } from './types';

const TIMEOUT_MS = 60_000; // Ziz may call tools before replying

async function request<T>(base: string, path: string, init: RequestInit & { token?: string | null } = {}): Promise<T> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), TIMEOUT_MS);
  const { token, headers, ...rest } = init;
  try {
    const res = await fetch(`${base}${path}`, {
      ...rest,
      signal: controller.signal,
      headers: {
        Accept: 'application/json',
        ...(typeof rest.body === 'string' ? { 'Content-Type': 'application/json' } : {}),
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...headers,
      },
    });
    const body = res.status === 204 ? null : await res.json().catch(() => null);
    if (!res.ok) {
      const lang = currentLanguage();
      const message = (body && typeof body.error === 'string' && body.error) || t(lang, 'http.serverStatus', res.status);
      throw new ApiError(message, res.status);
    }
    return body as T;
  } catch (e) {
    if (e instanceof ApiError) throw e;
    const lang = currentLanguage();
    if ((e as Error).name === 'AbortError') throw new ApiError(t(lang, 'http.timeout'));
    throw new ApiError(t(lang, 'http.noConnection'));
  } finally {
    clearTimeout(timer);
  }
}

export class HttpApi implements ZizApi {
  readonly isDemo = false;
  constructor(
    private readonly base: string,
    private token: string,
    private readonly onToken?: (token: string) => void,
  ) {}

  private rotatedAt = Date.now();
  private rotation: Promise<void> | null = null;

  private async ensureFreshToken() {
    if (Date.now() - this.rotatedAt < 20 * 24 * 60 * 60 * 1000) return;
    if (!this.rotation) {
      this.rotation = auth.rotate(this.base, this.token).then(({ token }) => {
        this.token = token;
        this.rotatedAt = Date.now();
        this.onToken?.(token);
      }).finally(() => { this.rotation = null; });
    }
    await this.rotation;
  }

  async logout() {
    await auth.logout(this.base, this.token);
  }

  private async get<T>(path: string) {
    await this.ensureFreshToken();
    return request<T>(this.base, path, { token: this.token });
  }
  private async send<T>(method: string, path: string, body?: unknown) {
    await this.ensureFreshToken();
    return request<T>(this.base, path, { method, token: this.token, body: body === undefined ? undefined : JSON.stringify(body) });
  }

  async listChats() {
    return (await this.get<{ chats: Chat[] }>('/v1/mobile/chats')).chats;
  }
  getChat(id: string) {
    return this.get<Chat>(`/v1/mobile/chats/${encodeURIComponent(id)}`);
  }
  async listMessages(chatId: string) {
    return (await this.get<{ messages: Message[] }>(`/v1/mobile/chats/${encodeURIComponent(chatId)}/messages`)).messages;
  }
  async sendMessage(chatId: string, { text, imageUri }: { text: string; imageUri?: string }) {
    await this.ensureFreshToken();
    const path = `/v1/mobile/chats/${encodeURIComponent(chatId)}/messages`;
    if (!imageUri) return this.send<SendResult>('POST', path, { text });
    // Photo: multipart, field "image" + optional "text".
    const form = new FormData();
    form.append('text', text);
    if (imageUri.startsWith('blob:') || imageUri.startsWith('data:')) {
      form.append('image', await (await fetch(imageUri)).blob(), 'photo.jpg');
    } else {
      form.append('image', { uri: imageUri, name: 'photo.jpg', type: 'image/jpeg' } as unknown as Blob);
    }
    return request<SendResult>(this.base, path, { method: 'POST', token: this.token, body: form });
  }
  async sendVoice(chatId: string, uri: string) {
    await this.ensureFreshToken();
    const form = new FormData();
    if (uri.startsWith('blob:') || uri.startsWith('data:')) form.append('audio', await (await fetch(uri)).blob(), 'voice.m4a');
    else form.append('audio', { uri, name: 'voice.m4a', type: 'audio/mp4' } as unknown as Blob);
    return request<SendResult>(this.base, `/v1/mobile/chats/${encodeURIComponent(chatId)}/messages`, { method: 'POST', token: this.token, body: form });
  }
  async clearMessages(chatId: string) {
    await this.ensureFreshToken();
    await request<null>(this.base, `/v1/mobile/chats/${encodeURIComponent(chatId)}/messages`, { method: 'DELETE', token: this.token });
  }
  async markRead(chatId: string) {
    await this.send<null>('POST', `/v1/mobile/chats/${encodeURIComponent(chatId)}/read`);
  }
  async listHeroes() {
    return (await this.get<{ heroes: Hero[] }>('/v1/mobile/heroes')).heroes;
  }
  createHero(input: NewHero) {
    return this.send<{ hero: Hero; chat: Chat }>('POST', '/v1/mobile/heroes', input);
  }
  updateHero(id: string, input: NewHero) {
    return this.send<{ hero: Hero; chat: Chat }>('PATCH', `/v1/mobile/heroes/${encodeURIComponent(id)}`, input);
  }
  async deleteHero(id: string) {
    await this.send<null>('DELETE', `/v1/mobile/heroes/${encodeURIComponent(id)}`);
  }
  openHeroChat(id: string) {
    return this.send<{ chat: Chat }>('POST', `/v1/mobile/heroes/${encodeURIComponent(id)}/chat`);
  }
  async listSkills() {
    return (await this.get<{ skills: Skill[] }>('/v1/mobile/skills')).skills;
  }
  setSkill(id: string, enabled: boolean) {
    return this.send<Skill>('PATCH', `/v1/mobile/skills/${encodeURIComponent(id)}`, { enabled });
  }
}

// Sign-in: a one-time code goes to the messenger the person already uses
// with Ziz (Telegram / WhatsApp / iMessage), then is exchanged for a token.
export const auth = {
  start: (base: string, handle: string) =>
    request<{ ok: true; channel: string }>(base, '/v1/mobile/auth/start', { method: 'POST', body: JSON.stringify({ handle }) }),
  verify: (base: string, handle: string, code: string) =>
    request<{ token: string; name: string }>(base, '/v1/mobile/auth/verify', { method: 'POST', body: JSON.stringify({ handle, code }) }),
  rotate: (base: string, token: string) => request<{ token: string }>(base, '/v1/mobile/auth/rotate', { method: 'POST', token }),
  logout: (base: string, token: string) => request<null>(base, '/v1/mobile/auth/logout', { method: 'POST', token }),
  health: (base: string) => request<{ ok: boolean }>(base, '/healthz'),
};

// Expo push token registration — see src/lib/push.ts for when these are
// called and docs/architecture/mobile-api.md's push section on the server.
export const push = {
  register: (base: string, authToken: string, pushToken: string, platform: 'ios' | 'android') =>
    request<null>(base, '/v1/mobile/push/register', { method: 'POST', token: authToken, body: JSON.stringify({ token: pushToken, platform }) }),
  unregister: (base: string, authToken: string, pushToken: string) =>
    request<null>(base, '/v1/mobile/push/register', { method: 'DELETE', token: authToken, body: JSON.stringify({ token: pushToken }) }),
};
