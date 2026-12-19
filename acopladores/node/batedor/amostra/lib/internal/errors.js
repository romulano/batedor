'use strict';

const codes = { __proto__: null, ERR_BINDING: 'ERR_BINDING' };

class NodeError extends Error {
  constructor(code, message) {
    super(message);
    this.code = code;
  }
}

module.exports = { codes, NodeError };
