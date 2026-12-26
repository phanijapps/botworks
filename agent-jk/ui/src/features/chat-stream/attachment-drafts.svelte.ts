import {
  chatAttachmentLimits, getAttachmentSubmission, stageChatAttachment,
  type AttachmentSubmission, type ChatAttachment, type ChatAttachmentInput, type ChatAttachmentLimits,
} from '../../shared/api/client';

type DraftFile = {
  key: string;
  name: string;
  size: number;
  source?: File;
  staged?: ChatAttachment;
  error?: string;
  uploading?: boolean;
};

export type AttachmentDraft = {
  files: DraftFile[];
  text: string;
  submission?: string;
  attempted: boolean;
  admittedRecovery?: boolean;
  phase: 'idle' | 'uploading' | 'sending';
  error: string;
};

const drafts = $state<Record<string, AttachmentDraft>>({});
const controllers = new Map<string, AbortController>();
let limits = $state<ChatAttachmentLimits>();
const storageKey = (session: string) => `karta.chat.attachments.${session}`;

function newID(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) => n.toString(16).padStart(2, '0')).join('');
}

export function attachmentDraft(session: string): AttachmentDraft | undefined {
  return drafts[storageKey(session)];
}

export function restoreAttachmentDraft(session: string): AttachmentDraft {
  const key = storageKey(session);
  if (!drafts[key]) {
    let saved: Partial<AttachmentDraft> = {};
    try { saved = JSON.parse(sessionStorage.getItem(key) ?? '{}') ?? {}; } catch { /* private storage can be disabled */ }
    drafts[key] = {
      files: Array.isArray(saved.files) ? saved.files.map((file) => ({ ...file, source: undefined, uploading: false })) : [],
      text: typeof saved.text === 'string' ? saved.text : '',
      submission: saved.submission,
      attempted: !!saved.attempted,
      admittedRecovery: !!saved.admittedRecovery,
      phase: 'idle',
      error: '',
    };
  }
  return drafts[key];
}

export function rememberAttachmentDraft(session: string) {
  const key = storageKey(session);
  const current = drafts[key];
  try {
    if (!current?.files.length) {
      sessionStorage.removeItem(key);
      return;
    }
    sessionStorage.setItem(key, JSON.stringify({
      text: current.text, submission: current.submission, attempted: current.attempted,
      admittedRecovery: current.admittedRecovery,
      files: current.files.map(({ key, name, size, staged }) => ({ key, name, size, staged })),
    }));
  } catch { /* the in-app draft still works if session storage is unavailable */ }
}

export function currentAttachmentLimits() { return limits; }

export async function refreshAttachmentLimits() {
  limits = await chatAttachmentLimits();
  return limits;
}

export function sizeLabel(bytes: number): string {
  return `${Number((bytes / (1 << 20)).toFixed(2))} MiB`;
}

export async function addDraftFiles(session: string, files: File[], rejectedFolder: boolean) {
  const current = restoreAttachmentDraft(session);
  if (current.phase !== 'idle' || current.attempted) return;
  const rejected = rejectedFolder ? ['Choose files individually. Folders cannot be attached.'] : [];
  try {
    const allowed = limits ?? await refreshAttachmentLimits();
    if (current.phase !== 'idle' || current.attempted) return;
    let total = current.files.reduce((sum, file) => sum + file.size, 0);
    for (const source of files) {
      const missing = current.files.find((file) => !file.source && !file.staged && file.name === source.name && file.size === source.size);
      if (source.size > allowed.max_file_bytes) {
        rejected.push(`${source.name} exceeds ${sizeLabel(allowed.max_file_bytes)} per file.`);
      } else if (missing) {
        missing.source = source;
        missing.error = undefined;
      } else if (current.files.length >= allowed.max_files || total + source.size > allowed.max_message_bytes) {
        rejected.push(`${source.name} exceeds the ${allowed.max_files}-file or ${sizeLabel(allowed.max_message_bytes)} message limit.`);
      } else {
        current.files.push({ key: newID(), name: source.name, size: source.size, source });
        current.submission = undefined;
        current.admittedRecovery = false;
        total += source.size;
      }
    }
  } catch (error) {
    rejected.push(error instanceof Error ? error.message : 'Could not add files.');
  }
  current.error = rejected.join(' ');
  rememberAttachmentDraft(session);
}

export function removeDraftFile(session: string, key: string) {
  const current = restoreAttachmentDraft(session);
  if (current.phase !== 'idle' || current.attempted) return;
  current.files = current.files.filter((file) => file.key !== key);
  current.submission = undefined;
  current.admittedRecovery = false;
  current.error = '';
  rememberAttachmentDraft(session);
}

export function clearAttachmentDraft(session: string) {
  const current = restoreAttachmentDraft(session);
  current.files = [];
  current.text = '';
  current.submission = undefined;
  current.attempted = false;
  current.admittedRecovery = false;
  current.phase = 'idle';
  current.error = '';
  rememberAttachmentDraft(session);
}

export function stopAttachmentUpload(session: string) {
  controllers.get(session)?.abort();
}

export async function stageAttachmentDraft(session: string): Promise<ChatAttachmentInput> {
  const current = restoreAttachmentDraft(session);
  const controller = new AbortController();
  controllers.set(session, controller);
  try {
    const allowed = await refreshAttachmentLimits();
    const files = current.files;
    if (!current.admittedRecovery && (files.length > allowed.max_files ||
        files.some((file) => file.size > allowed.max_file_bytes) ||
        files.reduce((size, file) => size + file.size, 0) > allowed.max_message_bytes)) {
      throw new Error(`Attachments must fit within ${sizeLabel(allowed.max_file_bytes)} per file and ${sizeLabel(allowed.max_message_bytes)} combined.`);
    }
    for (const file of files) {
      if (file.staged) continue;
      if (!file.source) throw new Error(`Select ${file.name} again to include it.`);
      file.uploading = true;
      file.error = undefined;
      try {
        file.staged = await stageChatAttachment(session, file.source, controller.signal);
        rememberAttachmentDraft(session);
      } catch (error) {
        file.error = controller.signal.aborted ? 'Upload cancelled' : (error instanceof Error ? error.message : 'Upload failed');
        throw new Error(`${file.name}: ${file.error}`);
      } finally {
        file.uploading = false;
      }
    }
    current.submission ??= newID();
    current.attempted = true;
    rememberAttachmentDraft(session);
    return { submission_id: current.submission, attachment_ids: current.files.map((file) => file.staged!.id) };
  } finally {
    controllers.delete(session);
  }
}

export async function reconcileAttachmentDraft(session: string): Promise<AttachmentSubmission | null> {
  const current = restoreAttachmentDraft(session);
  return current.submission ? getAttachmentSubmission(session, current.submission) : null;
}

export function restoreSteeredFiles(session: string, files: ChatAttachment[], submission: string | undefined, text: string) {
  const current = restoreAttachmentDraft(session);
  current.files.push(...files.map((file) => ({ key: newID(), name: file.name, size: file.size, staged: file })));
  current.submission = submission;
  current.admittedRecovery = !!submission;
  current.text = text;
  rememberAttachmentDraft(session);
}

export function acceptNativeAttachmentDrop(event: Event) {
  const detail = (event as CustomEvent<{
    session: string;
    files: ChatAttachment[] | null;
    failed: Pick<ChatAttachment, 'name' | 'size'>[] | null;
    errors: string[] | null;
  }>).detail;
  if (!detail?.session) return;
  void addNativeDraftFiles(detail.session, detail.files ?? [], detail.failed ?? [], detail.errors ?? []);
}

async function addNativeDraftFiles(session: string, files: ChatAttachment[], failed: Pick<ChatAttachment, 'name' | 'size'>[], errors: string[]) {
  const current = restoreAttachmentDraft(session);
  try {
    const allowed = await refreshAttachmentLimits();
    if (current.phase !== 'idle' || current.attempted) return;
    let total = current.files.reduce((sum, file) => sum + file.size, 0);
    const dropped = [
      ...files.map((file) => ({ name: file.name, size: file.size, staged: file })),
      ...failed.map((file) => ({ name: file.name, size: file.size, staged: undefined })),
    ];
    for (const file of dropped) {
      if (current.files.length >= allowed.max_files || file.size > allowed.max_file_bytes || total + file.size > allowed.max_message_bytes) {
        errors.push(`${file.name} exceeds the attachment limit.`);
        continue;
      }
      current.files.push({ key: newID(), ...file, error: file.staged ? undefined : 'Upload failed. Select again.' });
      current.submission = undefined;
      current.admittedRecovery = false;
      total += file.size;
    }
  } catch (error) {
    errors.push(error instanceof Error ? error.message : 'Could not add dropped files.');
  }
  current.error = errors.join(' ');
  rememberAttachmentDraft(session);
}
