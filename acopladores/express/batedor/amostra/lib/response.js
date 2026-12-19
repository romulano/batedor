'use strict';

var contentDisposition = require('content-disposition');
var encodeUrl = require('encodeurl');
var escapeHtml = require('escape-html');
var http = require('node:http');
var path = require('node:path');
var send = require('send');
var normalizeType = require('./utils').normalizeType;

var res = Object.create(http.ServerResponse.prototype);

module.exports = res;

res.status = function status(code) {
  this.statusCode = code;
  return this;
};

res.sendFile = function sendFile(filePath, options, callback) {
  var opts = options || {};
  if (!opts.root && !path.isAbsolute(filePath)) {
    throw new TypeError('path must be absolute or specify root to res.sendFile');
  }
  var file = send(this.req, encodeURI(filePath), opts);
  sendfile(this, file, opts, callback);
};

res.location = function location(url) {
  return this.set('Location', encodeUrl(url));
};

res.redirect = function redirect(url) {
  this.location(url);
  this.statusCode = 302;
  this.end('<p>Redirecting to ' + escapeHtml(url) + '</p>');
};

res.attachment = function attachment(filename) {
  this.set('Content-Type', normalizeType(path.extname(filename)).value);
  this.set('Content-Disposition', contentDisposition(filename));
  return this;
};

res.set =
res.header = function header(field, val) {
  this.setHeader(field, String(val));
  return this;
};

function sendfile(res, file, options, callback) {
  file.on('end', function onend() {
    if (callback) callback();
  });
  file.pipe(res);
}
