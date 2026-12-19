'use strict';

const kIncomingMessage = Symbol('IncomingMessage');
let cache;

function utcDate() {
  if (!cache) cache = new Date().toUTCString();
  return cache;
}

module.exports = {
  kIncomingMessage,
  utcDate,
};
