'use strict';

var proxyaddr = require('proxy-addr');
var qs = require('qs');
var querystring = require('node:querystring');

exports.normalizeType = function (type) {
  return ~type.indexOf('/') ? { value: type } : { value: type.slice(1) };
};

exports.compileQueryParser = function compileQueryParser(val) {
  switch (val) {
    case true:
    case 'simple':
      return querystring.parse;
    case 'extended':
      return parseExtendedQueryString;
    default:
      return val;
  }
};

exports.compileTrust = function (val) {
  if (typeof val === 'function') return val;
  return proxyaddr.compile(val || []);
};

function parseExtendedQueryString(str) {
  return qs.parse(str, { allowPrototypes: true });
}
