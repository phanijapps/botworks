export type ComposerRunSnapshot = {
  runId?: string;
  finishing: boolean;
  terminalAt: number;
};

export function createComposerActivity() {
  let session = '';
  let confirmed: string | undefined;
  let verified = false;
  let visible = true;
  let online = true;
  let dispatch: { started: number } | undefined;
  let lap = $state(0);
  let active = $state(false);
  let serial = 0;

  function clear() {
    active = false;
    lap = 0;
  }

  return {
    get active() { return active; },
    get lap() { return lap; },
    select(id: string) {
      if (id === session) return;
      session = id;
      confirmed = undefined;
      verified = false;
      dispatch = undefined;
      clear();
    },
    setVisible(value: boolean) {
      visible = value;
      if (!value) {
        lap = 0;
        if (!confirmed) active = false;
      }
    },
    disconnect() {
      online = false;
      dispatch = undefined;
      confirmed = undefined;
      verified = false;
      clear();
    },
    connect() {
      online = true;
    },
    dispatched(id: string) {
      if (id !== session) return () => {};
      const attempt = { started: Date.now() };
      dispatch = attempt;
      if (visible && online) {
        if (!active) lap = ++serial;
        active = true;
      }
      return () => {
        if (dispatch !== attempt) return;
        dispatch = undefined;
        if (!confirmed) clear();
      };
    },
    observe(id: string, snapshot: ComposerRunSnapshot | null) {
      if (id !== session || !online) return;
      if (!snapshot) {
        clear();
        confirmed = undefined;
        verified = false;
        return;
      }
      const previous = confirmed;
      confirmed = snapshot.runId ?? (snapshot.finishing ? previous : undefined);
      if (confirmed) {
        if (verified && confirmed !== previous && !dispatch && visible) lap = ++serial;
        active = true;
      } else if (previous || !dispatch || snapshot.terminalAt >= dispatch.started) {
        dispatch = undefined;
        clear();
      }
      verified = true;
    },
    suppressMotion(id: number) {
      if (id === lap) lap = 0;
    },
  };
}
