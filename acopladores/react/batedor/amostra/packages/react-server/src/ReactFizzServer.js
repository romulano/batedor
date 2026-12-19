/**
 * @flow
 */

import {pushStartInstance, pushTextInstance} from './ReactFizzConfig';

export function createRequest(
  children: mixed,
  resumableState: mixed,
  renderState: mixed,
  rootFormatContext: mixed,
): Object {
  return {children, resumableState, renderState, rootFormatContext, status: 0, chunks: []};
}

function renderNode(request: Object, node: any): void {
  if (typeof node === 'string') {
    pushTextInstance(request.chunks, node);
    return;
  }
  if (node && typeof node.type === 'string') {
    pushStartInstance(request.chunks, node.type, node.props);
  }
}

export function startWork(request: Object): void {
  renderNode(request, request.children);
}

export function startFlowing(request: Object, destination: Object): void {
  for (const chunk of request.chunks) {
    destination.write(chunk);
  }
}

export function abort(request: Object, reason: mixed): void {
  request.status = 2;
  request.fatalError = reason;
}
