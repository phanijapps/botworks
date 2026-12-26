import { getSessionDraft, putSessionDraft, ApiError } from '../../shared/api/client';

type Draft = {
  text: string; saved: string; revision?: number; edited: boolean;
  reading?: Promise<void>; writing?: Promise<boolean>; timer?: ReturnType<typeof setTimeout>;
};
const drafts = new Map<string, Draft>();
const statusListeners = new Set<(session: string, message: string) => void>();
export function onDraftStatus(listener: (session: string, message: string) => void) {
  statusListeners.add(listener);
  return () => statusListeners.delete(listener);
}
function report(session: string, message: string) {
  for (const listener of statusListeners) listener(session, message);
}
export async function resolveDraft(session: string, keepLocal: boolean): Promise<string | undefined> {
  const draft = entry(session);
  if (draft.writing) await draft.writing;
  try {
    const result = await getSessionDraft(session);
    if (typeof result.text !== 'string' || !Number.isSafeInteger(result.revision)) return undefined;
    draft.revision = result.revision;
    draft.saved = result.text;
    if (!keepLocal) draft.text = result.text;
    if (keepLocal && !await flushTextDraft(session)) return undefined;
    report(session, '');
    return draft.text;
  } catch {
    report(session, 'Could not reload the saved draft. Your text is retained here.');
    return undefined;
  }
}

function entry(session: string): Draft {
  let draft = drafts.get(session);
  if (!draft) { draft = { text: '', saved: '', edited: false }; drafts.set(session, draft); }
  return draft;
}

export function draftText(session: string): string | undefined {
  return drafts.get(session)?.text;
}

export async function restoreTextDraft(session: string): Promise<string> {
  const draft = entry(session);
  if (draft.revision === undefined && !draft.reading) {
    draft.reading = getSessionDraft(session).then(result => {
      if (typeof result.text !== 'string' || !Number.isSafeInteger(result.revision)) return;
      draft.revision = result.revision;
      draft.saved = result.text;
      if (!draft.edited) draft.text = result.text;
    }).catch(() => {}).finally(() => { draft.reading = undefined; });
  }
  await draft.reading;
  return draft.text;
}

export function rememberTextDraft(session: string, text: string) {
  if (!session) return;
  const draft = entry(session);
  if (draft.text === text) return;
  draft.text = text;
  draft.edited = true;
  clearTimeout(draft.timer);
  draft.timer = setTimeout(() => void flushTextDraft(session), 300);
}

export async function flushTextDraft(session: string, keepalive = false): Promise<boolean> {
  const draft = entry(session);
  clearTimeout(draft.timer);
  if (draft.writing) return draft.writing;
  const write = async () => {
    if (draft.revision === undefined) await restoreTextDraft(session);
    if (draft.revision === undefined) { report(session, 'Draft is unsaved. Retry when the daemon is available.'); return false; }
    while (draft.text !== draft.saved) {
      const text = draft.text;
      try {
        const result = await putSessionDraft(session, { text, revision: draft.revision }, keepalive);
        draft.revision = result.revision;
        draft.saved = result.text;
      } catch (error) {
        report(session, error instanceof ApiError && error.status === 409
          ? 'The saved draft changed in another window. Your text is retained here.'
          : 'Draft is unsaved. Retry when the daemon is available.');
        return false;
      }
    }
    report(session, '');
    return true;
  };
  draft.writing = write().finally(() => { draft.writing = undefined; });
  return draft.writing;
}
