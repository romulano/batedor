'use strict';

// Arranque: o que este arquivo carrega roda em todo processo node.
const { codes } = require('internal/errors');
const { deprecate } = require('internal/util');

function setupRealm(process) {
  process.binding = deprecate(process.binding, codes.ERR_BINDING);
  return process;
}

module.exports = { setupRealm };
