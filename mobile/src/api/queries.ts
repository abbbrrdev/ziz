import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { useT } from '@/i18n';
import { useSettings } from '@/store/settings';

import { useApi } from './index';
import type { Message, NewHero, Skill } from './types';

// Every key starts with the backend identity so demo and server data
// never mix in the cache.
function useScope() {
  const mode = useSettings((s) => s.mode);
  const serverUrl = useSettings((s) => s.serverUrl);
  return mode === 'server' ? `server:${serverUrl}` : 'demo';
}

export const keys = {
  chats: (s: string) => [s, 'chats'] as const,
  chat: (s: string, id: string) => [s, 'chat', id] as const,
  messages: (s: string, id: string) => [s, 'messages', id] as const,
  heroes: (s: string) => [s, 'heroes'] as const,
  skills: (s: string) => [s, 'skills'] as const,
};

export function useChats() {
  const api = useApi();
  const scope = useScope();
  return useQuery({ queryKey: keys.chats(scope), queryFn: () => api.listChats() });
}

export function useChat(id: string) {
  const api = useApi();
  const scope = useScope();
  return useQuery({ queryKey: keys.chat(scope, id), queryFn: () => api.getChat(id) });
}

export function useMessages(chatId: string) {
  const api = useApi();
  const scope = useScope();
  return useQuery({
    queryKey: keys.messages(scope, chatId),
    queryFn: () => api.listMessages(chatId),
    // Heroes "write first" on the server; poll while the chat is open.
    refetchInterval: api.isDemo ? false : 8000,
  });
}

// `clientId` is the id this message was first created with on the device
// (the optimistic tempId). It survives the server round-trip so the list's
// row key never changes under a message — only `id` does, when the
// optimistic entry is reconciled with the server's real one.
export type PendingMessage = Message & { pending?: true; failed?: true; clientId?: string };

export function useSendMessage(chatId: string) {
  const api = useApi();
  const scope = useScope();
  const qc = useQueryClient();
  const t = useT();
  const key = keys.messages(scope, chatId);

  return useMutation({
    mutationFn: ({ text, imageUri }: { text: string; imageUri?: string; tempId: string }) => api.sendMessage(chatId, { text, imageUri }),
    onMutate: async ({ text, imageUri, tempId }) => {
      await qc.cancelQueries({ queryKey: key });
      const base = { id: tempId, clientId: tempId, chatId, createdAt: new Date().toISOString(), pending: true as const, author: { id: 'me', name: t('common.you'), isMe: true, isAI: false } };
      const optimistic: PendingMessage = imageUri
        ? { ...base, type: 'image', uri: imageUri, text: text || undefined }
        : { ...base, type: 'text', text };
      qc.setQueryData<PendingMessage[]>(key, (old = []) => [...old, optimistic]);
    },
    onSuccess: ({ sent, replies }, { tempId }) => {
      // `sent.id` is the server's real id — swap it in, but keep `clientId:
      // tempId` so the row's React key (and this component's own "seen"
      // bookkeeping) doesn't change under it, which would otherwise unmount
      // and remount the bubble mid-send.
      qc.setQueryData<PendingMessage[]>(key, (old = []) => [...old.map((m) => (m.id === tempId ? { ...sent, clientId: tempId } : m)), ...replies]);
      qc.invalidateQueries({ queryKey: keys.chats(scope) });
    },
    onError: (_e, { tempId }) => {
      qc.setQueryData<PendingMessage[]>(key, (old = []) =>
        old.map((m) => (m.id === tempId ? { ...m, pending: undefined, failed: true } : m)),
      );
    },
  });
}

export function useSendVoice(chatId: string) {
  const api = useApi();
  const scope = useScope();
  const qc = useQueryClient();
  return useMutation({ mutationFn: (uri: string) => api.sendVoice(chatId, uri), onSuccess: () => {
    qc.invalidateQueries({ queryKey: keys.messages(scope, chatId) });
    qc.invalidateQueries({ queryKey: keys.chats(scope) });
  } });
}

export function useClearMessages(chatId: string) {
  const api = useApi();
  const scope = useScope();
  const qc = useQueryClient();
  const key = keys.messages(scope, chatId);
  return useMutation({
    mutationFn: () => api.clearMessages(chatId),
    onSuccess: () => {
      qc.setQueryData<PendingMessage[]>(key, []);
      qc.invalidateQueries({ queryKey: keys.chats(scope) });
    },
  });
}

export function useMarkRead(chatId: string) {
  const api = useApi();
  const scope = useScope();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api.markRead(chatId),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.chats(scope) }),
  });
}

export function useHeroes() {
  const api = useApi();
  const scope = useScope();
  return useQuery({ queryKey: keys.heroes(scope), queryFn: () => api.listHeroes() });
}

export function useCreateHero() {
  const api = useApi();
  const scope = useScope();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: NewHero) => api.createHero(input),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.heroes(scope) });
      qc.invalidateQueries({ queryKey: keys.chats(scope) });
    },
  });
}

export function useHeroActions() {
  const api = useApi();
  const scope = useScope();
  const qc = useQueryClient();
  const refresh = () => { qc.invalidateQueries({ queryKey: keys.heroes(scope) }); qc.invalidateQueries({ queryKey: keys.chats(scope) }); qc.invalidateQueries({ queryKey: [scope, 'chat'] }); };
  const update = useMutation({ mutationFn: ({ id, input }: { id: string; input: NewHero }) => api.updateHero(id, input), onSuccess: refresh });
  const remove = useMutation({ mutationFn: (id: string) => api.deleteHero(id), onSuccess: refresh });
  const open = useMutation({ mutationFn: (id: string) => api.openHeroChat(id), onSuccess: refresh });
  return { update, remove, open };
}

export function useSkills() {
  const api = useApi();
  const scope = useScope();
  return useQuery({ queryKey: keys.skills(scope), queryFn: () => api.listSkills() });
}

export function useToggleSkill() {
  const api = useApi();
  const scope = useScope();
  const qc = useQueryClient();
  const key = keys.skills(scope);
  return useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) => api.setSkill(id, enabled),
    onMutate: async ({ id, enabled }) => {
      await qc.cancelQueries({ queryKey: key });
      const prev = qc.getQueryData<Skill[]>(key);
      qc.setQueryData<Skill[]>(key, (old = []) => old.map((s) => (s.id === id ? { ...s, enabled } : s)));
      return { prev };
    },
    onError: (_e, _v, ctx) => ctx?.prev && qc.setQueryData(key, ctx.prev),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });
}
