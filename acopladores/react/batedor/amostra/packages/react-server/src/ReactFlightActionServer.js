/**
 * @flow
 */

import {
  resolveServerReference,
  preloadModule,
  requireModule,
} from 'react-client/src/ReactFlightClientConfig';

function loadServerReference<T>(bundlerConfig: mixed, id: string): Promise<T> {
  const serverReference = resolveServerReference<T>(bundlerConfig, id);
  const preloadPromise = preloadModule(serverReference);
  if (preloadPromise) {
    return preloadPromise.then(() => requireModule(serverReference));
  }
  return Promise.resolve(requireModule(serverReference));
}

export function decodeAction<T>(
  body: FormData,
  serverManifest: mixed,
): Promise<() => T> | null {
  let action = null;
  body.forEach((value, key) => {
    if (key.startsWith('$ACTION_ID_')) {
      action = loadServerReference(serverManifest, key.slice(11));
    }
  });
  return action;
}
