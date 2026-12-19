'use strict';

const { debuglog } = require('internal/util/debuglog');

function prepareExecution(options) {
  const permission = require('internal/process/permission');
  if (permission.isEnabled()) {
    debuglog('permissao ligada');
  }
  return options;
}

module.exports = { prepareExecution };
