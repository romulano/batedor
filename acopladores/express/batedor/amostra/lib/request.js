'use strict';

var http = require('node:http');
var parseRange = require('range-parser');
var proxyaddr = require('proxy-addr');

var req = Object.create(http.IncomingMessage.prototype);

module.exports = req;

req.get =
req.header = function header(name) {
  var lc = name.toLowerCase();
  switch (lc) {
    case 'referer':
    case 'referrer':
      return this.headers.referrer || this.headers.referer;
    default:
      return this.headers[lc];
  }
};

req.range = function range(size, options) {
  var range = this.get('Range');
  if (!range) return;
  return parseRange(size, range, options);
};

req.clientIp = function clientIp() {
  var trust = this.app.get('trust proxy fn');
  return proxyaddr(this, trust);
};
