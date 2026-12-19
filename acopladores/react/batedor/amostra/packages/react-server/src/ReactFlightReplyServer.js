/**
 * Amostra do acoplador react (formato do facebook/react): o servidor que decodifica o payload
 * que o CLIENTE manda (Server Actions / decodeReply).
 *
 * @flow
 */

import type {Thenable} from 'shared/ReactTypes';

import {
  resolveServerReference,
  requireModule,
} from 'react-client/src/ReactFlightClientConfig';
import hasOwnProperty from 'shared/hasOwnProperty';

export type Response = {
  _bundlerConfig: mixed,
  _formData: FormData,
  _chunks: Map<number, any>,
};

function parseModelString(
  response: Response,
  obj: Object,
  key: string,
  value: string,
): any {
  if (value[0] === '$') {
    switch (value[1]) {
      case 'F': {
        const id = parseInt(value.slice(2), 16);
        return loadServerReference(response, id);
      }
      case '@':
        return getChunk(response, parseInt(value.slice(2), 16));
    }
  }
  return value;
}

function reviveModel(
  response: Response,
  parentObj: any,
  parentKey: string,
  value: any,
): any {
  if (typeof value === 'string') {
    return parseModelString(response, parentObj, parentKey, value);
  }
  if (typeof value === 'object' && value !== null) {
    for (const key in value) {
      if (hasOwnProperty.call(value, key)) {
        value[key] = reviveModel(response, value, key, value[key]);
      }
    }
  }
  return value;
}

function loadServerReference(response: Response, id: number): Promise<mixed> {
  const ref = resolveServerReference(response._bundlerConfig, String(id));
  return requireModule(ref);
}

function getChunk(response: Response, id: number): any {
  return response._chunks.get(id);
}

export function createResponse(
  bundlerConfig: mixed,
  formData: FormData,
): Response {
  return {_bundlerConfig: bundlerConfig, _formData: formData, _chunks: new Map()};
}

export function getRoot<T>(response: Response): Thenable<T> {
  return getChunk(response, 0);
}

export function close(response: Response): void {
  const raiz = JSON.parse(String(response._formData.get('0')));
  response._chunks.set(0, reviveModel(response, {}, '', raiz));
}
