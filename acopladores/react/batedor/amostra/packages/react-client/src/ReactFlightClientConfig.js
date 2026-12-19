/**
 * @flow
 */

// Fork do bundler: no repositório de verdade este arquivo troca por build.
declare export function resolveServerReference<T>(config: mixed, id: string): mixed;
declare export function preloadModule(ref: mixed): null | Promise<void>;
declare export function requireModule<T>(ref: mixed): T;

export * from 'react-client/src/forks/ReactFlightClientConfig.custom';
