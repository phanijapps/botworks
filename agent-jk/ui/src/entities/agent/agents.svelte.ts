// Shared reactive agent roster store (entities layer: imports shared/ only).
// Consumed by App/Sidebar, Chat ($ autocomplete), and features/agents/ without
// any cross-feature imports.
import { listAgentsWithErrors, type AgentEntry, type RegistryLoadError } from '../../shared/api/client';

export interface AgentRoster {
  readonly list: AgentEntry[];
  readonly wardAgents: AgentEntry[];
  readonly loadErrors: RegistryLoadError[];
  readonly loaded: boolean;
  readonly loading: boolean;
  readonly unavailable: boolean;
  refresh: () => Promise<void>;
  byName: (name: string) => AgentEntry | undefined;
}

export function createAgentRoster(): AgentRoster {
  let list = $state<AgentEntry[]>([]);
  const wardAgents = $derived(list.filter((agent) => agent.type === 'ward' && !!agent.ward && agent.name !== 'intent-analyst'));
  let loadErrors = $state<RegistryLoadError[]>([]);
  let loaded = $state(false);
  let loading = $state(false);
  let unavailable = $state(false);
  let gen = 0;

  async function refresh() {
    const myGen = ++gen;
    loading = true;
    try {
      const res = await listAgentsWithErrors();
      if (myGen !== gen) return;
      unavailable = res.unavailable === true;
      if (unavailable) return;
      list = res.agents;
      loadErrors = res.loadErrors;
      loaded = true;
    } finally {
      if (myGen === gen) loading = false;
    }
  }

  return {
    get list() { return list; },
    get wardAgents() { return wardAgents; },
    get loadErrors() { return loadErrors; },
    get loaded() { return loaded; },
    get loading() { return loading; },
    get unavailable() { return unavailable; },
    refresh,
    byName(name: string) { return list.find((a) => a.name === name); },
  };
}
