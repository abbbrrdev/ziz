// Demo content, mirroring the concept boards. Used only in demo mode.
import type { Author, Chat, Hero, Message, Skill } from './types';

const now = () => new Date();
function at(daysAgo: number, h: number, m: number) {
  const d = now();
  d.setDate(d.getDate() - daysAgo);
  d.setHours(h, m, 0, 0);
  return d.toISOString();
}

export const me: Author = { id: 'me', name: 'Вы', isMe: true, isAI: false };
export const zizAuthor: Author = { id: 'ziz', name: 'Ziz', isMe: false, isAI: true };

export function seedHeroes(): Hero[] {
  return [
    {
      id: 'volt', name: 'Капитан Вольт', bio: 'Супергерой из Алматы. Спасает мир, но боится лифтов.',
      color: 'yellow', icon: 'bolt', traits: ['Весёлый', 'Смелый'], voice: 'Бодрый, громкий',
      writesFirst: true, canCall: true, visibility: 'friends', status: 'Пишет вам', online: true,
      mine: true, popular: true, createdAt: at(20, 10, 0),
    },
    {
      id: 'samga', name: 'Батыр Самға', bio: 'Степной батыр. Мудрые советы, немного хвастовства.',
      color: 'sand', icon: 'steppe', traits: ['Мудрый'], voice: 'Низкий, спокойный',
      writesFirst: true, canCall: true, visibility: 'all', status: 'Был вчера', online: false,
      mine: true, popular: true, createdAt: at(15, 10, 0),
    },
    {
      id: 'til', name: 'Профессор Тиль', bio: 'Объясняет физику на примерах из казана и плова.',
      color: 'mint', icon: 'flask', traits: ['Любопытный'], voice: 'Неторопливый',
      writesFirst: false, canCall: true, visibility: 'all', status: 'Был в пн', online: false,
      mine: true, popular: false, createdAt: at(3, 10, 0),
    },
    {
      id: 'gulzhan', name: 'Апай Гүлжан', bio: 'Знает рецепт на всё. Обидится, если не поел.',
      color: 'pink', icon: 'pot', traits: ['Строгий', 'Мудрый'], voice: 'Тёплый',
      writesFirst: true, canCall: true, visibility: 'friends', status: 'Был сегодня', online: false,
      mine: true, popular: true, createdAt: at(1, 10, 0),
    },
  ];
}

export function seedChats(): Chat[] {
  return [
    {
      id: 'ziz', kind: 'ziz', title: 'Ziz', avatar: { kind: 'ziz' }, isAI: true, pinned: true,
      lastMessage: 'Готово. Суббота, 20:00, у окна, на имя Рауан. Напомню в 18:30.',
      updatedAt: at(0, 9, 12), unread: 0,
    },
    {
      id: 'hero-volt', kind: 'hero', title: 'Капитан Вольт', heroId: 'volt', isAI: true, pinned: true,
      avatar: { kind: 'hero', icon: 'bolt', color: 'yellow' },
      lastMessage: 'Первый вопрос: «Расскажите о провале, которым гордитесь».', updatedAt: at(0, 8, 20), unread: 2,
    },
    {
      id: 'group-dr', kind: 'group', title: 'ДР Даника', subtitle: '3 человека и 2 ИИ', isAI: false, pinned: true,
      avatar: { kind: 'group', members: [
        { kind: 'person', initials: 'А', tint: 0 }, { kind: 'person', initials: 'Е', tint: 1 },
        { kind: 'ziz' }, { kind: 'hero', icon: 'pot', color: 'pink' },
      ] },
      lastMessage: 'Ziz: Заказал. Забирает Аружан, суббота 18:00.', updatedAt: at(1, 21, 52), unread: 0,
    },
    {
      id: 'hero-samga', kind: 'hero', title: 'Батыр Самға', heroId: 'samga', isAI: true, pinned: false,
      avatar: { kind: 'hero', icon: 'steppe', color: 'sand' },
      lastMessage: 'Выйди сегодня пораньше. Конь подождёт, а закат — нет.', updatedAt: at(0, 9, 41), unread: 1,
    },
    {
      id: 'person-apa', kind: 'person', title: 'Апа', isAI: false, pinned: true,
      avatar: { kind: 'person', initials: 'А', tint: 1 },
      lastMessage: 'Голосовое сообщение · 0:42', updatedAt: at(2, 19, 5), unread: 0,
    },
  ];
}

let n = 0;
const id = () => `seed-${++n}`;

// One hall row for the seatmap demo message below — xs can (and for the
// aisle to show up, must) skip numbers, same as a real kino.kz row.
const seatRow = (label: string, xs: number[], zone: 'free' | 'other' = 'free', taken: number[] = []) => ({
  label,
  seats: xs.map((x) => ({ place: String(x), x, status: (taken.includes(x) ? 'taken' : zone) as 'free' | 'other' | 'taken' })),
});

export function seedMessages(): Record<string, Message[]> {
  const volt: Author = { id: 'volt', name: 'Капитан Вольт', isMe: false, isAI: true };
  const samga: Author = { id: 'samga', name: 'Батыр Самға', isMe: false, isAI: true };
  const gulzhan: Author = { id: 'gulzhan', name: 'Апай Гүлжан', isMe: false, isAI: true, color: '#F7DCE5' };
  const aruzhan: Author = { id: 'aruzhan', name: 'Аружан', isMe: false, isAI: false };
  const erlan: Author = { id: 'erlan', name: 'Ерлан', isMe: false, isAI: false };
  const apa: Author = { id: 'apa', name: 'Апа', isMe: false, isAI: false };

  return {
    ziz: [
      { id: id(), chatId: 'ziz', author: me, createdAt: at(0, 9, 2), type: 'text', text: 'Забронируй столик на двоих в «Алтын Шатыр» на 19:30, у окна' },
      { id: id(), chatId: 'ziz', author: zizAuthor, createdAt: at(0, 9, 4), type: 'event', icon: 'call', text: 'Ziz позвонил в ресторан · 1:12', action: 'Запись' },
      { id: id(), chatId: 'ziz', author: zizAuthor, createdAt: at(0, 9, 4), type: 'text', text: 'У окна свободно только в 20:00. В 19:30 — у бара. Как лучше?' },
      { id: id(), chatId: 'ziz', author: zizAuthor, createdAt: at(0, 9, 4), type: 'choices', options: [{ label: '20:00 у окна', value: '20:00 у окна' }, { label: '19:30 у бара', value: '19:30 у бара' }] },
      { id: id(), chatId: 'ziz', author: me, createdAt: at(0, 9, 6), type: 'text', text: '20:00 у окна', reaction: 'heart' },
      { id: id(), chatId: 'ziz', author: zizAuthor, createdAt: at(0, 9, 7), type: 'text', text: 'Готово. Суббота, 20:00, у окна, на имя Рауан. Напомню в 18:30.' },
      { id: id(), chatId: 'ziz', author: me, createdAt: at(0, 9, 10), type: 'text', text: 'И сделай приглашение на свадьбу Айгерим и Арман, 12 июня' },
      { id: id(), chatId: 'ziz', author: zizAuthor, createdAt: at(0, 9, 12), type: 'link', title: 'Приглашение на свадьбу', host: 'ziz.kz', url: 'https://ziz.kz',
        cover: { bg: '#4A0E17', fg: '#F6EEE3', kicker: '12 · 06 · 2027', headline: 'Айгерим & Арман' } },
      { id: id(), chatId: 'ziz', author: me, createdAt: at(0, 9, 14), type: 'text', text: 'Возьми два места на Голодные игры, сеанс в 18:35' },
      { id: id(), chatId: 'ziz', author: zizAuthor, createdAt: at(0, 9, 15), type: 'seatmap', title: 'Arsenal, зал 3', rows: [
        seatRow('5', [1, 2, 3, 4, 5, 6, 7, 11, 12, 13, 14, 15, 16, 17], 'free', [12, 13]),
        seatRow('6', [1, 2, 3, 4, 5, 6, 7, 11, 12, 13, 14, 15, 16, 17], 'free', [5, 6]),
        seatRow('7', [1, 2, 3, 4, 5, 6, 7, 11, 12, 13, 14, 15, 16, 17]),
        seatRow('10', [3, 4, 5, 6, 7, 8], 'other', [5, 6]),
      ] },
    ],
    'hero-volt': [
      { id: id(), chatId: 'hero-volt', author: volt, createdAt: at(0, 8, 15), type: 'text', text: 'Напарник, тревога! Вижу в твоём календаре: собеседование в пятницу.' },
      { id: id(), chatId: 'hero-volt', author: volt, createdAt: at(0, 8, 15), type: 'text', text: 'Предлагаю тренировку. Я играю суровую эйчарку, ты — героя. Лифты не используем.' },
      { id: id(), chatId: 'hero-volt', author: me, createdAt: at(0, 8, 17), type: 'text', text: 'Давай. Только не слишком суровую' },
      { id: id(), chatId: 'hero-volt', author: volt, createdAt: at(0, 8, 18), type: 'voice', seconds: 18 },
      { id: id(), chatId: 'hero-volt', author: volt, createdAt: at(0, 8, 18), type: 'text', text: 'Первый вопрос: «Расскажите о провале, которым гордитесь».' },
      { id: id(), chatId: 'hero-volt', author: volt, createdAt: at(0, 8, 19), type: 'event', icon: 'memory', text: 'Вольт запомнил: собеседование в пятницу, 11:00', action: 'Память' },
    ],
    'hero-samga': [
      { id: id(), chatId: 'hero-samga', author: samga, createdAt: at(0, 9, 41), type: 'text', text: 'Выйди сегодня пораньше. Конь подождёт, а закат — нет.' },
    ],
    'group-dr': [
      { id: id(), chatId: 'group-dr', author: aruzhan, createdAt: at(1, 21, 40), type: 'text', text: 'Кто берёт торт на субботу?' },
      { id: id(), chatId: 'group-dr', author: zizAuthor, createdAt: at(1, 21, 41), type: 'text', text: 'Могу заказать. В «Тәтті» медовик 1,5 кг, заберёте в субботу в 18:00. Голосуем?' },
      { id: id(), chatId: 'group-dr', author: zizAuthor, createdAt: at(1, 21, 41), type: 'poll', options: [{ label: 'Медовик', votes: 3 }, { label: 'Наполеон', votes: 1 }] },
      { id: id(), chatId: 'group-dr', author: gulzhan, createdAt: at(1, 21, 44), type: 'text', text: 'Медовик — правильно. И свечи не забудьте, в прошлый раз задували зажигалку.' },
      { id: id(), chatId: 'group-dr', author: erlan, createdAt: at(1, 21, 46), type: 'text', text: 'Ахаха, апай всё помнит' },
      { id: id(), chatId: 'group-dr', author: me, createdAt: at(1, 21, 50), type: 'text', text: '@Ziz заказывай медовик и 10 свечей' },
      { id: id(), chatId: 'group-dr', author: zizAuthor, createdAt: at(1, 21, 52), type: 'text', text: 'Заказал. Забирает Аружан, суббота 18:00, ул. Кенесары 40. Напомню ей за час.' },
    ],
    'person-apa': [
      { id: id(), chatId: 'person-apa', author: apa, createdAt: at(2, 19, 5), type: 'voice', seconds: 42 },
    ],
  };
}

export function seedSkills(): Skill[] {
  return [
    { id: 'calls', title: 'Брони и звонки', subtitle: 'Звонит в рестораны, салоны, кино', icon: 'phone', color: '#2FA35A', enabled: true, section: 'enabled' },
    { id: 'invites', title: 'Приглашения', subtitle: 'Сайты на свадьбу, той, день рождения', icon: 'mail', color: '#7A1424', enabled: true, section: 'enabled' },
    { id: 'google', title: 'Gmail и Календарь', subtitle: 'Почта и встречи', icon: 'calendar', color: '#E5484D', enabled: true, section: 'enabled' },
    { id: 'food', title: 'Трекер питания', subtitle: 'Фото тарелки — и запись готова', icon: 'food', color: '#FF8A3D', enabled: false, section: 'catalog' },
    { id: 'photo-search', title: 'Найти по фото', subtitle: 'Где купить вещь в Казахстане', icon: 'search', color: '#3B82F6', enabled: false, section: 'catalog' },
    { id: 'egov', title: 'Документы и eGov', subtitle: 'Сроки прав, страховки, техосмотра', icon: 'gov', color: '#11606A', enabled: false, section: 'catalog' },
    { id: 'statements', title: 'Разбор выписки', subtitle: 'Найдёт лишние подписки', icon: 'doc', color: '#45454C', enabled: false, section: 'catalog' },
    { id: 'usd-morning', title: 'Курс доллара по утрам', subtitle: 'Сделал Ерлан · 1,2 тыс. добавили', icon: 'grid', color: '#DCEFE3', enabled: false, section: 'community', author: { initials: 'Е', tint: 1 } },
  ];
}
