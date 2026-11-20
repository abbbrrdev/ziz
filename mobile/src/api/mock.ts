// In-memory backend for demo mode. Behaves like the server: latency,
// replies from the right author, chat list ordering, unread counters.
import { me, seedChats, seedHeroes, seedMessages, seedSkills, zizAuthor } from './seed';
import { ApiError, type Author, type Chat, type Hero, type Message, type MessageBody, type NewHero, type SendResult, type Skill, type ZizApi } from './types';

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
const uid = () => Math.random().toString(36).slice(2, 10);
const iso = () => new Date().toISOString();

const DEMO_NOTE =
  'Это демо-режим: я показываю, как будет выглядеть приложение. Подключите сервер Ziz в настройках — и я отвечу по-настоящему.';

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
    if (!chat) throw new ApiError('Чат не найден', 404);
    return chat;
  }

  async listMessages(chatId: string): Promise<Message[]> {
    await wait(120);
    return [...(this.messages[chatId] ?? [])];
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
    const base = { id: uid(), chatId, author: me, createdAt: iso() };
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

    const author = this.replyAuthor(chat, text);
    if (author.id === 'ziz') return [{ author, type: 'text', text: DEMO_NOTE }];

    const hero = this.heroes.find((h) => h.id === author.id);
    const line = hero?.traits.includes('Мудрый')
      ? 'Хороший вопрос. Отвечу, как только Ziz подключат к серверу — пока я только в демо.'
      : 'Принято, напарник! Пока я в демо-режиме, но скоро смогу ответить по-настоящему.';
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
    const preview = m.type === 'text' ? m.text : m.type === 'voice' ? 'Голосовое сообщение' : m.type === 'image' ? 'Фото' : 'Вложение';
    chat.lastMessage = chat.kind === 'group' && !m.author.isMe ? `${m.author.name}: ${preview}` : preview;
  }

  async listHeroes(): Promise<Hero[]> {
    await wait(120);
    return [...this.heroes];
  }

  async createHero(input: NewHero): Promise<{ hero: Hero; chat: Chat }> {
    await wait(500);
    const hero: Hero = {
      ...input, id: uid(), status: 'Новый', online: true, mine: true, popular: false, createdAt: iso(),
    };
    this.heroes.unshift(hero);
    const greeting = `Привет! Я ${hero.name}. ${hero.bio.split('.')[0]}. О чём поговорим?`;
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

  async listSkills(): Promise<Skill[]> {
    await wait(100);
    return [...this.skills];
  }

  async setSkill(id: string, enabled: boolean): Promise<Skill> {
    const skill = this.skills.find((s) => s.id === id);
    if (!skill) throw new ApiError('Навык не найден', 404);
    skill.enabled = enabled;
    skill.section = enabled ? 'enabled' : skill.author ? 'community' : 'catalog';
    await wait(150);
    return { ...skill };
  }
}
