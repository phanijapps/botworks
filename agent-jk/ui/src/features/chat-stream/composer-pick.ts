// A skill the person picked for the next message (S2b) — the decisions,
// pure. The composer calls these; the daemon's half (S2a) admits the pick.
// The decisions live here so each one is tested on its own.
import type { ChatPickInput, Skill } from '../../shared/api/client';

export type PickedSkill = { name: string; hash?: string };

export type PickInput = {
  /** The active session is a research session (an agent chat or a goal run). */
  isResearch: boolean;
  /** The slash query when the whole draft is one (`/`, `/pdf`); null otherwise. */
  query: string | null;
  /** The draft as typed. */
  draft: string;
  /** The skill chosen in the menu. */
  skill: Skill;
};

export type PickAction =
  /** Quick Chat: set the chip; the draft with the query consumed, prose kept. */
  | { kind: 'pick'; pick: PickedSkill; draft: string; announcement: string }
  /** An agent chat, or a leading `$agent` command: today's sentence, typed. */
  | { kind: 'type'; draft: string }
  /** Neither: a reason, shown in the composer. */
  | { kind: 'refuse'; reason: string };

const DOLLAR_AGENT = /^\s*\$[A-Za-z0-9_-]+\b/;

/** What choosing a skill in the menu does with the draft. */
export function applySkillPick(input: PickInput): PickAction {
  const { draft, query, skill } = input;
  if (input.isResearch || DOLLAR_AGENT.test(draft)) {
    // the sentence a goal run reads: the query is dropped, other prose kept
    const prefix = query !== null ? '' : draft.trimEnd();
    return { kind: 'type', draft: `${prefix}${prefix ? '\n' : ''}Use the ${skill.name} skill. ` };
  }
  if (!skill.content_hash) {
    return { kind: 'refuse', reason: `${skill.name} can't be picked here — its file couldn't be read. Choose another, or reload it from Settings.` };
  }
  // only the query goes — "/" and "/pdf" open the menu — keeping leading
  // whitespace; the Skill button, which opens on any draft, removes nothing
  const after = query !== null ? draft.replace(/\/[\w-]*$/, '') : draft;
  return {
    kind: 'pick',
    pick: { name: skill.name, hash: skill.content_hash },
    draft: after,
    announcement: `${skill.name} picked for this message.`,
  };
}

export type SendBlockInput = {
  pick: PickedSkill | null;
  /** The active session is a research session. */
  isResearch: boolean;
  /** The text as typed, untrimmed. */
  text: string;
  /** Files staged for the send. */
  files: number;
  /** The send would update a running exchange. */
  updating: boolean;
  /** The draft is a leading `$agent` command. */
  dollarCommand: boolean;
  /** A forced new turn (Send now) beside a queued instruction. */
  forced: boolean;
};

/** Why a picked draft may not be sent; '' when it may. A pick rides a plain
 * Quick Chat message — anything else would drop it, so nothing is sent and
 * the reason is shown. */
export function pickedSendBlock(input: SendBlockInput): string {
  if (!input.pick) return '';
  const remove = 'Remove the picked skill to send it another way.';
  if (input.isResearch) return `A picked skill rides a plain Quick Chat message. ${remove}`;
  if (input.dollarCommand) return `A picked skill can't ride an agent command. ${remove}`;
  if (input.updating) return `A picked skill can't ride an update to a running exchange. ${remove}`;
  if (input.files > 0) return `A picked skill can't be sent with files yet. ${remove}`;
  if (input.forced) return `A picked skill can't ride Send now. ${remove}`;
  if (!input.text.trim()) return 'Type a message for the picked skill.';
  return '';
}

/** The request fields a pick adds, or undefined for none. */
export function pickRequest(pick: PickedSkill | null): ChatPickInput | undefined {
  if (!pick) return undefined;
  return { skill: pick.name, ...(pick.hash ? { skill_hash: pick.hash } : {}) };
}
