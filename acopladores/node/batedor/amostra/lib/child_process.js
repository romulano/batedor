'use strict';

const EventEmitter = require('events');
const { normalizeSpawnArguments } = require('internal/child_process');

class ChildProcess extends EventEmitter {
  constructor() {
    super();
    this._handle = null;
  }

  spawn(options) {
    return this._handle.spawn(options);
  }

  kill(sig) {
    return this._handle.kill(sig);
  }
}

function normalizeExecArgs(command, options) {
  return normalizeSpawnArguments(command, options);
}

function execSync(command, options) {
  const opts = normalizeExecArgs(command, options);
  const ret = spawnSync(opts.file, opts.options);
  return ret.stdout;
}

module.exports = {
  ChildProcess,
  execSync,
};
