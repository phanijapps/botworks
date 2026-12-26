export const agentNavigationKey = Symbol('agent navigation');
export type RegisterAgentDraft = (isDirty: () => boolean) => () => void;
