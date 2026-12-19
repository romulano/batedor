'use strict';

const { validateHeaderValue } = require('_http_outgoing');
const { kIncomingMessage, utcDate } = require('internal/http');

function Server(options, requestListener) {
  this.timeout = 0;
  this.connections = [];
  this.on('request', requestListener);
}

Server.prototype.close = function close() {
  this.closeIdleConnections();
  return this;
};

Server.prototype.closeIdleConnections = function closeIdleConnections() {
  for (const conn of this.connections) conn.destroy();
};

function parserOnIncoming(server, socket, state, req, keepAlive) {
  if (req.headers.expect !== undefined) {
    return handleExpect(server, req);
  }
  const res = new ServerResponse(req);
  res.setHeader('Date', utcDate());
  server.emit('request', req, res);
  return 0;
}

function handleExpect(server, req) {
  const valor = req.headers.expect;
  checkInvalidHeaderChar(valor);
  return valor;
}

class ServerResponse {
  constructor(req) {
    this.req = req;
    this[kIncomingMessage] = req;
    this._headers = { __proto__: null };
  }

  setHeader(name, value) {
    validateHeaderValue(name, value);
    this._headers[name] = value;
    return this;
  }

  writeHead(statusCode, reason) {
    this.statusCode = statusCode;
    this.#marcar(reason);
  }

  _implicitHeader() {
    this.writeHead(200);
  }

  #marcar(reason) {
    this.statusMessage = reason;
  }
}

module.exports = {
  Server,
  ServerResponse,
  parserOnIncoming,
};
