/**
 * @flow
 */

import escapeTextForBrowser from './escapeTextForBrowser';
import sanitizeURL from '../shared/sanitizeURL';

type Chunk = string;

function stringToChunk(content: string): Chunk {
  return content;
}

function pushAttribute(target: Array<Chunk>, name: string, value: mixed): void {
  if (name === 'children' || name === 'dangerouslySetInnerHTML') {
    return;
  }
  if (name === 'href' || name === 'src') {
    value = sanitizeURL(value);
  }
  target.push(stringToChunk(' ' + name + '="' + escapeTextForBrowser((value: any)) + '"'));
}

export function pushTextInstance(target: Array<Chunk>, text: string): boolean {
  target.push(stringToChunk(escapeTextForBrowser(text)));
  return true;
}

export function pushStartInstance(target: Array<Chunk>, type: string, props: Object): null {
  target.push(stringToChunk('<' + type));
  for (const propKey in props) {
    pushAttribute(target, propKey, props[propKey]);
  }
  target.push(stringToChunk('>'));
  return null;
}

export function createResumableState(options: mixed): Object {
  return {options};
}

export function createRenderState(): Object {
  return {};
}

export function createRootFormatContext(): Object {
  return {insertionMode: 0};
}
