import type { AgentEntry, Skill } from '../../shared/api/client';

export type Suggestion = { key: string; name: string; secondary?: string; description?: string; kind: 'agent'|'skill' };

export function companionAgents(agents: readonly AgentEntry[]): AgentEntry[] {
  return agents.filter(agent => agent.type === 'companion' && agent.name !== 'intent-analyst' && !!agent.description?.trim());
}

export function allowsCompanions(agent: AgentEntry): boolean {
  return agent.tools === undefined || agent.tools.includes('delegate_run');
}

export function delegationPrompt(name: string, task = ''): string {
  return `Delegate to $${name}: ${task}`;
}

/** A leading slash command; ordinary paths or text stay unchanged. */
export function skillCommandQuery(draft: string): string | null {
  return /^\s*\/([\w-]*)$/.exec(draft)?.[1] ?? null;
}

export function matchingSkills(query: string, skills: readonly Skill[]): Skill[] {
  const term = query.toLowerCase();
  return skills.filter(skill => skill.name.toLowerCase().includes(term) || skill.description.toLowerCase().includes(term));
}
