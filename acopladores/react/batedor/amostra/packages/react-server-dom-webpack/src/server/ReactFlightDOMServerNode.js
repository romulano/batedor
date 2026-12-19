/**
 * @flow
 */

import type {Thenable} from 'shared/ReactTypes';

import noop from 'shared/noop';
import {
  createResponse,
  close,
  getRoot,
} from 'react-server/src/ReactFlightReplyServer';
import {decodeAction as decodeActionImpl} from 'react-server/src/ReactFlightActionServer';

type ServerManifest = {[id: string]: mixed};

function decodeReply<T>(
  body: string | FormData,
  webpackMap: ServerManifest,
): Thenable<T> {
  if (typeof body === 'string') {
    const form = new FormData();
    form.append('0', body);
    body = form;
  }
  const response = createResponse(webpackMap, body);
  const root = getRoot<T>(response);
  close(response);
  noop();
  return root;
}

function decodeAction<T>(body: FormData, serverManifest: ServerManifest): Promise<() => T> | null {
  return decodeActionImpl(body, serverManifest);
}

export {decodeReply, decodeAction};
