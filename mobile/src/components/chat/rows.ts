import type { PendingMessage } from '@/api/queries';
import type { Language } from '@/i18n';
import { dayStamp } from '@/lib/format';

export type ChoicesMessage = Extract<PendingMessage, { type: 'choices' }>;
export type PickerStep = { key: string; question: ChoicesMessage; answer?: string };

export type Row =
  | { kind: 'day'; key: string; label: string }
  | { kind: 'msg'; key: string; message: PendingMessage; showName: boolean; tail: boolean; gapBefore: boolean }
  | { kind: 'picker'; key: string; steps: PickerStep[] };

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
export function buildRows(messages: PendingMessage[], isGroup: boolean, lang: Language): Row[] {
  const rows: Row[] = [];
  messages.forEach((m, i) => {
    const prev = messages[i - 1];
    const next = messages[i + 1];
    const t = new Date(m.createdAt).getTime();
    const newBlock = !prev || t - new Date(prev.createdAt).getTime() > GAP_MS;
    if (newBlock) rows.push({ kind: 'day', key: `day-${rowId(m)}`, label: dayStamp(m.createdAt, lang) });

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
  return groupPickers(rows);
}

// scanPickerChain looks for a run starting at rows[start] where an
// assistant 'choices' message is immediately followed by a user 'text'
// message matching one of its options, immediately followed by another
// 'choices' message, and so on — the "pick a movie, pick a time, pick a
// cinema" pattern a kino_sessions/show_options round-trip produces. Any
// other message in between (an explanation, a day divider, a free-typed
// reply) ends the chain there.
function scanPickerChain(rows: Row[], start: number): { steps: PickerStep[]; consumed: number } {
  const first = rows[start];
  if (first.kind !== 'msg' || first.message.type !== 'choices') return { steps: [], consumed: 0 };
  const steps: PickerStep[] = [{ key: first.key, question: first.message }];
  let j = start + 1;
  for (;;) {
    const answer = rows[j];
    if (!answer || answer.kind !== 'msg' || answer.message.type !== 'text') break;
    const open = steps[steps.length - 1];
    // The outgoing text is the tapped option's *value*, not its label (see
    // ChoiceOption) — matching on value is also what makes same-looking
    // options (several branches, all labelled "Del Papa") resolve to the
    // right one instead of all matching the first option with that label.
    const answerText = answer.message.text;
    const picked = open.question.options.find((o) => o.value === answerText);
    if (!picked) break;
    open.answer = picked.label;
    const nextQuestion = rows[j + 1];
    if (nextQuestion && nextQuestion.kind === 'msg' && nextQuestion.message.type === 'choices') {
      steps.push({ key: nextQuestion.key, question: nextQuestion.message });
      j += 2;
      continue;
    }
    j += 1;
    break;
  }
  return { steps, consumed: j - start };
}

// groupPickers turns every 'choices' message — standalone or chained — into
// one 'picker' row, so any show_options/ask_choice prompt gets the same
// boxed container instead of bare pills floating in the chat, and a real
// multi-step chain (pick a movie, pick a time, pick a cinema) updates in
// place instead of stacking a new bubble pair per step.
function groupPickers(rows: Row[]): Row[] {
  const out: Row[] = [];
  let i = 0;
  while (i < rows.length) {
    const { steps, consumed } = scanPickerChain(rows, i);
    if (steps.length >= 1) {
      out.push({ kind: 'picker', key: steps[0].key, steps });
      i += consumed;
    } else {
      out.push(rows[i]);
      i += 1;
    }
  }
  return out;
}
