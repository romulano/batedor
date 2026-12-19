'use strict';

const { Server, ServerResponse } = require('_http_server');
const { methods } = require('_http_common');

function createServer(opts, requestListener) {
  return new Server(opts, requestListener);
}

module.exports = {
  METHODS: methods,
  Server,
  ServerResponse,
  createServer,
};
