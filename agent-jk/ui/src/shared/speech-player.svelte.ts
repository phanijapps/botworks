import { cancelSpeechJob, getSpeechJob, getSpeechSegment, previewSpeech, startMessageSpeech, type SpeechJob, type SpeechSelection } from './api/client';

type PlaybackState = 'idle' | 'preparing' | 'playing' | 'paused' | 'finished' | 'failed';

function createSpeechPlayer() {
  let key = $state('');
  let state = $state<PlaybackState>('idle');
  let error = $state('');
  let currentJob: SpeechJob | undefined;
  let controller: AbortController | undefined;
  let context: AudioContext | undefined;
  let node: AudioBufferSourceNode | undefined;
  let progress = $state('');
  let segment = $state(0);
  let total = $state(0);

  function stop() {
    controller?.abort();
    controller = undefined;
    try { node?.stop(); } catch { /* already ended */ }
    node = undefined;
    if (currentJob?.token) void cancelSpeechJob(currentJob.id, currentJob.token);
    currentJob = undefined;
    if (context) void context.close().catch(() => undefined);
    context = undefined;
    key = '';
    state = 'idle';
    error = '';
    progress = '';
    segment = total = 0;
  }

  async function waitForAudio(job: SpeechJob, index: number, signal: AbortSignal) {
    if (!job.token) throw new Error('Speech job did not provide playback access.');
    const token = job.token;
    while (true) {
      signal.throwIfAborted();
      const snapshot = await getSpeechJob(job.id, token, signal);
      if (snapshot.state === 'failed') throw new Error(snapshot.error || 'Speech generation failed.');
      if (snapshot.ready_segments > index) return getSpeechSegment(job.id, token, index, signal);
      await new Promise(resolve => setTimeout(resolve, 250));
    }
  }

  async function play(id: string, create: () => Promise<SpeechJob>) {
    stop();
    key = id;
    state = 'preparing';
    const active = new AbortController();
    controller = active;
    let ownedJob: SpeechJob | undefined;
    try {
      const audio = new AudioContext();
      context = audio;
      // Resume inside the initiating user gesture, before network waits.
      await audio.resume();
      active.signal.throwIfAborted();
      ownedJob = await create();
      if (active.signal.aborted) {
        if (ownedJob.token) void cancelSpeechJob(ownedJob.id, ownedJob.token);
        return;
      }
      currentJob = ownedJob;
      total = ownedJob.total_segments;
      for (let i = 0; i < ownedJob.total_segments; i++) {
        const bytes = await waitForAudio(ownedJob, i, active.signal);
        const buffer = await audio.decodeAudioData(bytes);
        active.signal.throwIfAborted();
        segment = i + 1;
        progress = `${segment} / ${total}`;
        const source = audio.createBufferSource();
        node = source;
        source.buffer = buffer;
        source.connect(audio.destination);
        if (audio.state === 'running') state = 'playing';
        await new Promise<void>(resolve => {
          const ended = () => { active.signal.removeEventListener('abort',ended); source.disconnect(); resolve(); };
          source.onended = ended;
          active.signal.addEventListener('abort',ended,{once:true});
          source.start();
        });
        active.signal.throwIfAborted();
      }
      if (controller === active) state = 'finished';
    } catch (cause) {
      if (controller === active && !active.signal.aborted) {
        error = cause instanceof Error ? cause.message : 'Could not play speech.';
        state = 'failed';
      }
    } finally {
      if (ownedJob?.token) void cancelSpeechJob(ownedJob.id, ownedJob.token);
      if (controller === active) {
        currentJob = undefined;
        if (context) void context.close().catch(() => undefined);
        context = undefined;
        node = undefined;
      }
    }
  }
  async function pause() {
    if (!context || state !== 'playing') return;
    const audio=context;const owner=controller;
    await audio.suspend();
    if (context===audio && controller===owner) state = 'paused';
  }
  async function resume() {
    if (!context || state !== 'paused') return;
    const audio=context;const owner=controller;
    await audio.resume();
    if (context===audio && controller===owner) state = 'playing';
  }

  return {
    get key() { return key; }, get state() { return state; }, get error() { return error; },
    get progress() { return progress; },
    read(session: string, message: string, selection?: SpeechSelection) {
      return play(`${session}:${message}`, () => startMessageSpeech(session, message, selection));
    },
    preview(selection: SpeechSelection) {
      return play('speech-preview', () => previewSpeech(selection));
    },
    stop, pause, resume,
  };
}

export const speechPlayer = createSpeechPlayer();
