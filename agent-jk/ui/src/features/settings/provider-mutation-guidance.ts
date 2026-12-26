import type { MutationFailure } from '../../shared/api/client';

export const mutationGuidance: Record<MutationFailure['code'], string> = {
    duplicate_name: 'A provider with that name already exists. Pick another name.',
    origin_protected: 'This provider is declared in ~/.zbot/config.yaml — edit that file instead.',
    provider_limit: 'The provider list is full. Delete one before adding another.',
    keyring_unavailable: 'The OS keyring is unavailable (is it running and unlocked?). The provider was not saved.',
    invalid_provider: 'Check the highlighted fields — names are lowercase kebab (1–64 chars), URLs absolute http(s).',
    invalid_request: 'The request was malformed. Check the fields and retry.',
    daemon: 'The daemon connection failed. Is zbotd running?',
  };
