/**
 * @flow
 */

import {
  createRequest,
  startWork,
  startFlowing,
  abort,
} from 'react-server/src/ReactFizzServer';
import {
  createResumableState,
  createRenderState,
  createRootFormatContext,
} from 'react-dom-bindings/src/server/ReactFizzConfigDOM';

type PipeableStream = {
  abort(reason: mixed): void,
  pipe<T>(destination: T): T,
};

function createRequestImpl(children: mixed, options: mixed): Object {
  return createRequest(
    children,
    createResumableState(options),
    createRenderState(),
    createRootFormatContext(),
  );
}

function renderToPipeableStream(children: mixed, options?: mixed): PipeableStream {
  const request = createRequestImpl(children, options);
  startWork(request);
  return {
    pipe<T>(destination: T): T {
      startFlowing(request, (destination: any));
      return destination;
    },
    abort(reason: mixed) {
      abort(request, reason);
    },
  };
}

export {renderToPipeableStream};
