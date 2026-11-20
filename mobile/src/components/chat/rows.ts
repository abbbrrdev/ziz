import type { PendingMessage } from '@/api/queries';
import { dayStamp } from '@/lib/format';

export type Row =
  | { kind: 'day'; key: string; label: string }
  | { kind: 'msg'; key: string; message: PendingMessage; showName: boolean; tail: boolean; gapBefore: boolean };

const GAP_MS = 60 * 60 * 1000;

// The stable identity of a message row: the optimistic tempId survives the
// server round-trip as `clientId`, while `id` itself is swapped out — keying
// off `id` directly would make FlatList unmount/remount the bubble (and
// replay its entering animation) the moment a send is confirmed.
export function rowId(m: PendingMessage): string {
  return m.clientId ?? m.id;
}

// Turns a chronological list into display rows: day dividers after long
// gaps, sender names in groups, and tails only on the last bubble of a run.
export function buildRows(messages: PendingMessage[], isGroup: boolean): Row[] {
  const rows: Row[] = [];
  messages.forEach((m, i) => {
    const prev = messages[i - 1];
    const next = messages[i + 1];
    const t = new Date(m.createdAt).getTime();
    const newBlock = !prev || t - new Date(prev.createdAt).getTime() > GAP_MS;
    if (newBlock) rows.push({ kind: 'day', key: `day-${rowId(m)}`, label: dayStamp(m.createdAt) });

    const sameAsPrev = !!prev && !newBlock && prev.author.id === m.author.id;
    const sameAsNext = !!next && next.author.id === m.author.id && new Date(next.createdAt).getTime() - t <= GAP_MS;
    const bubbleLike = m.type === 'text' || m.type === 'voice' || m.type === 'image';
    rows.push({
      kind: 'msg',
      key: rowId(m),
      message: m,
      showName: isGroup && !m.author.isMe && !sameAsPrev && m.type !== 'event',
      tail: bubbleLike && !(sameAsNext && (next.type === 'text' || next.type === 'voice' || next.type === 'image')),
      gapBefore: !!prev && !sameAsPrev && !newBlock,
    });
  });
  return rows;
}
