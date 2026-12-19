'use strict';

var finalhandler = require('finalhandler');
var View = require('./view');
var compileTrust = require('./utils').compileTrust;
var compileQueryParser = require('./utils').compileQueryParser;
var Router = require('router');

var app = exports = module.exports = {};

app.init = function init() {
  this.settings = Object.create(null);
  this.defaultConfiguration();
};

app.defaultConfiguration = function defaultConfiguration() {
  this.set('query parser', 'simple');
  this.set('trust proxy', false);
  this.router = new Router({ caseSensitive: false, strict: false });
};

app.handle = function handle(req, res, callback) {
  var done = callback || finalhandler(req, res, { onerror: logerror.bind(this) });
  this.router.handle(req, res, done);
};

app.set = function set(setting, val) {
  if (arguments.length === 1) {
    return this.settings[setting];
  }
  this.settings[setting] = val;
  switch (setting) {
    case 'query parser':
      this.settings['query parser fn'] = compileQueryParser(val);
      break;
    case 'trust proxy':
      this.settings['trust proxy fn'] = compileTrust(val);
      break;
  }
  return this;
};

app.render = function render(name, options, callback) {
  var view = new View(name, { root: this.set('views'), engines: {} });
  tryRender(view, options, callback);
};

function logerror(err) {
  console.error(err.stack || err.toString());
}

function tryRender(view, options, callback) {
  try {
    view.render(options, callback);
  } catch (err) {
    callback(err);
  }
}
