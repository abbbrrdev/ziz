// In-memory backend for demo mode. Behaves like the server: latency,
// replies from the right author, chat list ordering, unread counters.
import { currentLanguage, t } from '@/i18n';

import { seedChats, seedHeroes, seedMessages, seedSkills, zizAuthor } from './seed';
import { ApiError, type Author, type Chat, type Hero, type Message, type MessageBody, type NewHero, type SendResult, type Skill, type ZizApi } from './types';

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
const uid = () => Math.random().toString(36).slice(2, 10);
const iso = () => new Date().toISOString();

export class MockApi implements ZizApi {
  readonly isDemo = true;
  private chats = seedChats();
  private messages = seedMessages();
  private heroes = seedHeroes();
  private skills = seedSkills();

  async listChats(): Promise<Chat[]> {
    await wait(120);
    return [...this.chats].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
  }

  async getChat(id: string): Promise<Chat> {
    await wait(40);
    const chat = this.chats.find((c) => c.id === id);
    if (!chat) throw new ApiError(t(currentLanguage(), 'mock.chatNotFound'), 404);
    return chat;
  }

  async listMessages(chatId: string): Promise<Message[]> {
    await wait(120);
    return [...(this.messages[chatId] ?? [])];
  }

  async sendVoice(_chatId: string, _uri: string): Promise<SendResult> {
    throw new ApiError(t(currentLanguage(), 'hero.demoVoice'));
  }

  async clearMessages(chatId: string): Promise<void> {
    await wait(120);
    this.messages[chatId] = [];
  }

  async markRead(chatId: string): Promise<void> {
    const chat = this.chats.find((c) => c.id === chatId);
    if (chat) chat.unread = 0;
  }

  async sendMessage(chatId: string, { text, imageUri }: { text: string; imageUri?: string }): Promise<SendResult> {
    const chat = await this.getChat(chatId);
    // Matches queries.ts's useSendMessage optimistic author exactly, so a
    // just-sent bubble's name doesn't flip languages the moment this reply
    // swaps in for the optimistic one.
    const author: Author = { id: 'me', name: t(currentLanguage(), 'common.you'), isMe: true, isAI: false };
    const base = { id: uid(), chatId, author, createdAt: iso() };
    const sent: Message = imageUri ? { ...base, type: 'image', uri: imageUri, text: text || undefined } : { ...base, type: 'text', text };
    this.push(chatId, sent);
    await wait(900 + Math.random() * 600);

    const replies = this.reply(chat, text).map<Message>((body) => ({
      id: uid(), chatId, createdAt: iso(), ...body,
    }) as Message);
    replies.forEach((m) => this.push(chatId, m));
    return { sent, replies };
  }

  private reply(chat: Chat, text: string): ({ author: Author } & MessageBody)[] {
    if (chat.kind === 'person') return [];
    if (chat.kind === 'group' && !/@\S/.test(text)) return [];

    const lang = currentLanguage();
    const author = this.replyAuthor(chat, text);
    if (author.id === 'ziz') return [{ author, type: 'text', text: t(lang, 'mock.demoNotice') }];

    const hero = this.heroes.find((h) => h.id === author.id);
    const line = hero?.traits.includes('Мудрый') ? t(lang, 'mock.wiseReply') : t(lang, 'mock.defaultReply');
    return [{ author, type: 'text', text: line }];
  }

  private replyAuthor(chat: Chat, text: string): Author {
    if (chat.kind === 'hero' && chat.heroId) {
      const hero = this.heroes.find((h) => h.id === chat.heroId);
      if (hero) return { id: hero.id, name: hero.name, isMe: false, isAI: true };
    }
    if (chat.kind === 'group') {
      const hero = this.heroes.find((h) => text.toLowerCase().includes(`@${h.name.toLowerCase()}`));
      if (hero) return { id: hero.id, name: hero.name, isMe: false, isAI: true };
    }
    return zizAuthor;
  }

  private push(chatId: string, m: Message) {
    (this.messages[chatId] ??= []).push(m);
    const chat = this.chats.find((c) => c.id === chatId);
    if (!chat) return;
    chat.updatedAt = m.createdAt;
    const lang = currentLanguage();
    const preview =
      m.type === 'text' ? m.text : m.type === 'voice' ? t(lang, 'mock.previewVoice') : m.type === 'image' ? t(lang, 'mock.previewPhoto') : t(lang, 'mock.previewAttachment');
    chat.lastMessage = chat.kind === 'group' && !m.author.isMe ? `${m.author.name}: ${preview}` : preview;
  }

  async listHeroes(): Promise<Hero[]> {
    await wait(120);
    return [...this.heroes];
  }

  async createHero(input: NewHero): Promise<{ hero: Hero; chat: Chat }> {
    await wait(500);
    const lang = currentLanguage();
    const hero: Hero = {
      ...input, id: uid(), status: t(lang, 'mock.heroStatusNew'), online: true, mine: true, popular: false, createdAt: iso(),
    };
    this.heroes.unshift(hero);
    const greeting = t(lang, 'mock.heroGreeting', hero.name, hero.bio.split('.')[0]);
    const chat: Chat = {
      id: `hero-${hero.id}`, kind: 'hero', title: hero.name, heroId: hero.id, isAI: true, pinned: false,
      avatar: { kind: 'hero', icon: hero.icon, color: hero.color },
      lastMessage: greeting, updatedAt: iso(), unread: 1,
    };
    this.chats.unshift(chat);
    this.messages[chat.id] = [{
      id: uid(), chatId: chat.id, createdAt: iso(), type: 'text', text: greeting,
      author: { id: hero.id, name: hero.name, isMe: false, isAI: true },
    }];
    return { hero, chat };
  }

  async updateHero(id: string, input: NewHero): Promise<{ hero: Hero; chat: Chat }> {
    const hero = this.heroes.find((h) => h.id === id && h.mine);
    const chat = this.chats.find((c) => c.heroId === id);
    if (!hero || !chat) throw new ApiError('Hero not found', 404);
    Object.assign(hero, input);
    Object.assign(chat, { title: hero.name, avatar: { kind: 'hero', icon: hero.icon, color: hero.color } });
    return { hero: { ...hero }, chat: { ...chat } };
  }
  async deleteHero(id: string): Promise<void> {
    const hero = this.heroes.find((h) => h.id === id && h.mine);
    if (!hero) throw new ApiError('Hero not found', 404);
    this.heroes = this.heroes.filter((h) => h.id !== id);
    const ids = this.chats.filter((c) => c.heroId === id).map((c) => c.id);
    this.chats = this.chats.filter((c) => c.heroId !== id);
    ids.forEach((chatId) => delete this.messages[chatId]);
  }
  async openHeroChat(id: string): Promise<{ chat: Chat }> {
    let chat = this.chats.find((c) => c.heroId === id);
    if (!chat) {
      const hero = this.heroes.find((h) => h.id === id);
      if (!hero) throw new ApiError('Hero not found', 404);
      chat = { id: `hero-${hero.id}`, kind: 'hero', title: hero.name, heroId: hero.id, isAI: true, pinned: false, avatar: { kind: 'hero', icon: hero.icon, color: hero.color }, lastMessage: '', updatedAt: iso(), unread: 0 };
      this.chats.unshift(chat);
    }
    return { chat };
  }

  async listSkills(): Promise<Skill[]> {
    await wait(100);
    return [...this.skills];
  }

  async setSkill(id: string, enabled: boolean): Promise<Skill> {
    const skill = this.skills.find((s) => s.id === id);
    if (!skill) throw new ApiError(t(currentLanguage(), 'mock.skillNotFound'), 404);
    skill.enabled = enabled;
    skill.section = enabled ? 'enabled' : skill.author ? 'community' : 'catalog';
    await wait(150);
    return { ...skill };
  }
}
