'use strict';

var fs = require('node:fs');
var path = require('node:path');

module.exports = View;

function View(name, options) {
  this.root = options.root;
  this.ext = path.extname(name);
  var mod = this.ext.slice(1);
  if (!options.engines[this.ext]) {
    var fn = require(mod).__express;
    options.engines[this.ext] = fn;
  }
  this.engine = options.engines[this.ext];
  this.path = this.lookup(name);
}

View.prototype.lookup = function lookup(name) {
  var roots = [].concat(this.root);
  var achado;
  for (var i = 0; i < roots.length && !achado; i++) {
    achado = this.resolve(path.resolve(roots[i]), name);
  }
  return achado;
};

View.prototype.render = function render(options, callback) {
  this.engine(this.path, options, callback);
};

View.prototype.resolve = function resolve(dir, file) {
  var alvo = path.join(dir, file);
  var stat = tryStat(alvo);
  return stat && stat.isFile() ? alvo : undefined;
};

function tryStat(p) {
  try {
    return fs.statSync(p);
  } catch (e) {
    return undefined;
  }
}
