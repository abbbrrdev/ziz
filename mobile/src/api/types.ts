// Contract shared by the demo backend and the real Ziz server
// (docs/tasks/48-mobile-api.md describes the HTTP side).

export type HeroIcon = 'bolt' | 'steppe' | 'flask' | 'pot' | 'rocket';

export type Avatar =
  | { kind: 'ziz' }
  | { kind: 'hero'; icon: HeroIcon; color: string }
  | { kind: 'person'; initials: string; tint: number }
  | { kind: 'group'; members: Avatar[] };

export type ChatKind = 'ziz' | 'hero' | 'group' | 'person';

export type Chat = {
  id: string;
  kind: ChatKind;
  title: string;
  subtitle?: string; // group: "3 человека и 2 ИИ"
  avatar: Avatar;
  isAI: boolean;
  lastMessage: string;
  updatedAt: string; // ISO
  unread: number;
  pinned: boolean;
  heroId?: string;
};

export type Author = {
  id: string;
  name: string;
  isMe: boolean;
  isAI: boolean;
  color?: string; // heroes in a group get their own bubble tint
};

// Label is what the person sees on the button; Value is the exact text
// that comes back as their next message when they tap it — the two can
// (and for same-looking options, like several branches of one place, must)
// differ, since there's no subtitle here to show the distinguishing detail.
export type ChoiceOption = { label: string; value: string };

// A kino.kz-style hall grid for the "seatmap" message — every seat, not just
// a handful of picks. x is the seat's column position in the real hall,
// including aisle gaps (a row can jump straight from 7 to 11); rendering
// must lay seats out by x, not by array index, so the illustration's aisles
// line up the way they do on the actual site.
export type SeatStatus = 'free' | 'other' | 'taken';
export type SeatmapSeat = { place: string; x: number; status: SeatStatus };
export type SeatmapRow = { label: string; seats: SeatmapSeat[] };

export type Message = {
  id: string;
  chatId: string;
  author: Author;
  createdAt: string;
  reaction?: 'heart';
} & MessageBody;

export type MessageBody =
  | { type: 'text'; text: string }
  | { type: 'event'; icon: 'call' | 'memory'; text: string; action?: string }
  | { type: 'choices'; options: ChoiceOption[] }
  | { type: 'voice'; seconds: number; uri?: string; text?: string }
  | { type: 'poll'; options: { label: string; votes: number }[] }
  | { type: 'link'; title: string; host: string; url: string; cover: { bg: string; fg: string; kicker: string; headline: string } }
  | { type: 'image'; uri: string; text?: string }
  | { type: 'seatmap'; title: string; rows: SeatmapRow[] };

export type HeroTrait = 'Весёлый' | 'Любопытный' | 'Мудрый' | 'С сарказмом' | 'Строгий';
export type Visibility = 'me' | 'friends' | 'all';

export type Hero = {
  id: string;
  name: string;
  bio: string;
  color: string; // heroColors id
  icon: HeroIcon;
  traits: string[];
  voice: string;
  writesFirst: boolean;
  canCall: boolean;
  visibility: Visibility;
  status: string; // "Пишет вам", "Был вчера"
  online: boolean;
  mine: boolean;
  popular: boolean;
  createdAt: string;
};

export type NewHero = Pick<Hero, 'name' | 'bio' | 'color' | 'icon' | 'traits' | 'voice' | 'writesFirst' | 'canCall' | 'visibility'>;

export type Skill = {
  id: string;
  title: string;
  subtitle: string;
  icon: SkillIcon;
  color: string;
  enabled: boolean;
  section: 'enabled' | 'catalog' | 'community';
  author?: { initials: string; tint: number };
};

export type SkillIcon = 'phone' | 'mail' | 'calendar' | 'food' | 'search' | 'gov' | 'doc' | 'grid';

export type SendResult = { sent: Message; replies: Message[] };

export interface ZizApi {
  readonly isDemo: boolean;
  listChats(): Promise<Chat[]>;
  getChat(id: string): Promise<Chat>;
  listMessages(chatId: string): Promise<Message[]>;
  sendMessage(chatId: string, input: { text: string; imageUri?: string }): Promise<SendResult>;
  sendVoice(chatId: string, uri: string): Promise<SendResult>;
  clearMessages(chatId: string): Promise<void>;
  markRead(chatId: string): Promise<void>;
  listHeroes(): Promise<Hero[]>;
  createHero(input: NewHero): Promise<{ hero: Hero; chat: Chat }>;
  updateHero(id: string, input: NewHero): Promise<{ hero: Hero; chat: Chat }>;
  deleteHero(id: string): Promise<void>;
  openHeroChat(id: string): Promise<{ chat: Chat }>;
  listSkills(): Promise<Skill[]>;
  setSkill(id: string, enabled: boolean): Promise<Skill>;
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status?: number,
  ) {
    super(message);
  }
}
